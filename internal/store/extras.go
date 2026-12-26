package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/T4HD3R/watchpost/internal/domain"
)

// ---------------------------------------------------------------------------
// Template Revisions & Rollback
// ---------------------------------------------------------------------------

func (s *Store) ListTemplateRevisions(ctx context.Context, templateID string) ([]domain.TemplateRevision, error) {
	if _, err := s.GetTemplate(ctx, templateID); err != nil {
		return nil, err
	}
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, template_id, version, snapshot_json, created_by, created_at
		FROM template_revisions
		WHERE template_id = ?
		ORDER BY version DESC
	`, templateID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.TemplateRevision, 0)
	for rows.Next() {
		var rev domain.TemplateRevision
		var snapJSON, created string
		if err := rows.Scan(&rev.ID, &rev.TemplateID, &rev.Version, &snapJSON, &rev.CreatedBy, &created); err != nil {
			return nil, err
		}
		rev.Snapshot = unmarshalJSON(snapJSON, domain.ContentTemplate{})
		rev.CreatedAt = parseTime(created)
		items = append(items, rev)
	}
	return items, rows.Err()
}

// RollbackTemplate restores a ContentTemplate to the snapshot stored at targetVersion,
// incrementing its version monotonically and appending a new revision entry for auditability.
func (s *Store) RollbackTemplate(ctx context.Context, templateID string, targetVersion int, actor string) (domain.ContentTemplate, error) {
	now := s.clock.Now()
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return domain.ContentTemplate{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var snapJSON string
	err = tx.QueryRowContext(ctx, `
		SELECT snapshot_json FROM template_revisions WHERE template_id = ? AND version = ?
	`, templateID, targetVersion).Scan(&snapJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ContentTemplate{}, domain.NotFoundError("template_revision", templateID)
	}
	if err != nil {
		return domain.ContentTemplate{}, err
	}
	snap := unmarshalJSON(snapJSON, domain.ContentTemplate{})

	var curVersion int
	var key, cat string
	var isBuiltin int
	var createdStr string
	err = tx.QueryRowContext(ctx, `
		SELECT version, key, category, is_builtin, created_at
		FROM content_templates WHERE id = ?
	`, templateID).Scan(&curVersion, &key, &cat, &isBuiltin, &createdStr)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ContentTemplate{}, domain.NotFoundError("template", templateID)
	}
	if err != nil {
		return domain.ContentTemplate{}, err
	}

	restored := snap
	restored.ID = templateID
	restored.Key = key
	restored.Category = domain.ChannelCategory(cat)
	restored.IsBuiltin = isBuiltin != 0
	restored.Version = curVersion + 1
	restored.CreatedAt = parseTime(createdStr)
	restored.UpdatedAt = now
	if restored.Theme == "" {
		restored.Theme = "clean"
	}
	if restored.FormatConfig == nil {
		restored.FormatConfig = map[string]any{}
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE content_templates
		SET name = ?, mode = ?, theme = ?, subject_tpl = ?, blocks_json = ?,
		    markdown_tpl = ?, html_tpl = ?, text_tpl = ?, json_tpl = ?, format_config_json = ?,
		    enabled = ?, version = ?, updated_at = ?
		WHERE id = ?
	`,
		restored.Name, string(restored.Mode), restored.Theme, restored.SubjectTpl, marshalJSON(restored.Blocks),
		restored.MarkdownTpl, restored.HTMLTpl, restored.TextTpl, restored.JSONTpl, marshalJSON(restored.FormatConfig),
		boolToInt(restored.Enabled), restored.Version, formatTime(restored.UpdatedAt), restored.ID,
	)
	if err != nil {
		return domain.ContentTemplate{}, err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO template_revisions (id, template_id, version, snapshot_json, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, domain.NewID("rev"), restored.ID, restored.Version, marshalJSON(restored), actor, formatTime(now))
	if err != nil {
		return domain.ContentTemplate{}, err
	}

	if err := tx.Commit(); err != nil {
		return domain.ContentTemplate{}, err
	}
	return restored, nil
}

// ---------------------------------------------------------------------------
// Name / Key Lookups (for Config Export/Import)
// ---------------------------------------------------------------------------

func (s *Store) GetWatchSourceByName(ctx context.Context, name string) (domain.WatchSource, error) {
	var src domain.WatchSource
	var rec, ign, en int
	var inc, exc, ev, created, updated string
	var lastRec sql.NullString
	err := s.readDB.QueryRowContext(ctx, `
		SELECT id, name, path, recursive, include_globs, exclude_globs, events,
		       ignore_hidden, settle_seconds, enabled, last_reconciled_at, created_at, updated_at
		FROM watch_sources WHERE name = ?
	`, name).Scan(&src.ID, &src.Name, &src.Path, &rec, &inc, &exc, &ev, &ign, &src.SettleSeconds, &en, &lastRec, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return src, domain.NotFoundError("watch_source", name)
	}
	if err != nil {
		return src, err
	}
	src.Recursive = rec != 0
	src.IgnoreHidden = ign != 0
	src.Enabled = en != 0
	src.IncludeGlobs = unmarshalJSON(inc, []string{"*"})
	src.ExcludeGlobs = unmarshalJSON(exc, []string{})
	src.Events = normalizeWatchEvents(unmarshalJSON(ev, []string{"created", "modified"}))
	src.LastReconciledAt = parseTimePtr(lastRec)
	src.CreatedAt = parseTime(created)
	src.UpdatedAt = parseTime(updated)
	return src, nil
}

func (s *Store) GetChannelByName(ctx context.Context, name string) (domain.Channel, error) {
	ch, err := scanChannelRow(s.readDB.QueryRowContext(ctx, selectChannelSQL+" WHERE name = ?", name))
	if errors.Is(err, sql.ErrNoRows) {
		return ch, domain.NotFoundError("channel", name)
	}
	return ch, err
}

func (s *Store) GetTemplateByKey(ctx context.Context, key string) (domain.ContentTemplate, error) {
	t, err := scanTemplateRow(s.readDB.QueryRowContext(ctx, selectTemplateSQL+" WHERE key = ?", key))
	if errors.Is(err, sql.ErrNoRows) {
		return t, domain.NotFoundError("template", key)
	}
	return t, err
}

func (s *Store) GetRuleByName(ctx context.Context, name string) (domain.Rule, error) {
	r, err := scanRuleRow(s.readDB.QueryRowContext(ctx, selectRuleSQL+" WHERE name = ?", name))
	if errors.Is(err, sql.ErrNoRows) {
		return r, domain.NotFoundError("rule", name)
	}
	if err != nil {
		return r, err
	}
	actions, err := s.loadRuleActions(ctx, r.ID)
	if err != nil {
		return r, err
	}
	r.Actions = actions
	return r, nil
}

// ---------------------------------------------------------------------------
// Users Update / Delete
// ---------------------------------------------------------------------------

func (s *Store) CountAdmins(ctx context.Context) (int, error) {
	var count int
	err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = ? AND enabled = 1`, string(domain.RoleAdmin)).Scan(&count)
	return count, err
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	return s.scanUser(s.readDB.QueryRowContext(ctx, `
		SELECT id, username, email, display_name, avatar_url, password_hash, role, enabled, last_login_at, created_at, updated_at
		FROM users WHERE LOWER(email) = LOWER(?) AND email != ''
	`, strings.TrimSpace(email)))
}

func (s *Store) UpdateUser(ctx context.Context, u domain.User) (domain.User, error) {
	u.UpdatedAt = s.clock.Now()
	res, err := s.writeDB.ExecContext(ctx, `
		UPDATE users
		SET email = ?, display_name = ?, avatar_url = ?, role = ?, enabled = ?, updated_at = ?
		WHERE id = ?
	`, u.Email, u.DisplayName, u.AvatarURL, string(u.Role), boolToInt(u.Enabled), formatTime(u.UpdatedAt), u.ID)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return u, domain.ConflictError("email address is already in use", map[string]any{"field": "email", "email": u.Email})
		}
		return u, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return u, domain.NotFoundError("user", u.ID)
	}
	if !u.Enabled {
		_, _ = s.writeDB.ExecContext(ctx, `DELETE FROM user_sessions WHERE user_id = ?`, u.ID)
	}
	return s.GetUserByID(ctx, u.ID)
}

func (s *Store) UpdateUserProfile(ctx context.Context, id, displayName, email, avatarURL string) (domain.User, error) {
	now := s.clock.Now()
	res, err := s.writeDB.ExecContext(ctx, `
		UPDATE users
		SET display_name = ?, email = ?, avatar_url = ?, updated_at = ?
		WHERE id = ?
	`, displayName, email, avatarURL, formatTime(now), id)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return domain.User{}, domain.ConflictError("email address is already in use", map[string]any{"field": "email", "email": email})
		}
		return domain.User{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.User{}, domain.NotFoundError("user", id)
	}
	return s.GetUserByID(ctx, id)
}

func (s *Store) DeleteUser(ctx context.Context, id string) error {
	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.NotFoundError("user", id)
	}
	return nil
}

// ---------------------------------------------------------------------------
// OIDC Providers & User OIDC Identities
// ---------------------------------------------------------------------------

const selectOIDCProviderSQL = `
	SELECT id, slug, name, issuer_url, client_id, client_secret_enc, scopes,
	       authorization_endpoint, token_endpoint, userinfo_endpoint, jwks_uri,
	       username_claim, email_claim, name_claim, default_role, auto_create_users,
	       allowed_domains_json, enabled, created_at, updated_at
	FROM oidc_providers`

func scanOIDCProviderRow(row interface{ Scan(dest ...any) error }) (domain.OIDCProvider, error) {
	var p domain.OIDCProvider
	var role, domainsJSON, created, updated string
	var autoCreate, en int
	err := row.Scan(
		&p.ID, &p.Slug, &p.Name, &p.IssuerURL, &p.ClientID, &p.ClientSecret, &p.Scopes,
		&p.AuthorizationEndpoint, &p.TokenEndpoint, &p.UserInfoEndpoint, &p.JWKSURI,
		&p.UsernameClaim, &p.EmailClaim, &p.NameClaim, &role, &autoCreate,
		&domainsJSON, &en, &created, &updated,
	)
	if err != nil {
		return p, err
	}
	p.DefaultRole = domain.UserRole(role)
	p.AutoCreateUsers = autoCreate != 0
	p.AllowedDomains = unmarshalJSON(domainsJSON, []string{})
	p.Enabled = en != 0
	p.CreatedAt = parseTime(created)
	p.UpdatedAt = parseTime(updated)
	return p, nil
}

func (s *Store) CreateOIDCProvider(ctx context.Context, p domain.OIDCProvider) (domain.OIDCProvider, error) {
	now := s.clock.Now()
	if p.ID == "" {
		p.ID = domain.NewID("idp")
	}
	if p.Scopes == "" {
		p.Scopes = "openid profile email"
	}
	if p.UsernameClaim == "" {
		p.UsernameClaim = "preferred_username"
	}
	if p.EmailClaim == "" {
		p.EmailClaim = "email"
	}
	if p.NameClaim == "" {
		p.NameClaim = "name"
	}
	if !p.DefaultRole.Valid() {
		p.DefaultRole = domain.RoleViewer
	}
	if p.AllowedDomains == nil {
		p.AllowedDomains = []string{}
	}
	p.CreatedAt = now
	p.UpdatedAt = now

	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO oidc_providers (
			id, slug, name, issuer_url, client_id, client_secret_enc, scopes,
			authorization_endpoint, token_endpoint, userinfo_endpoint, jwks_uri,
			username_claim, email_claim, name_claim, default_role, auto_create_users,
			allowed_domains_json, enabled, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		p.ID, p.Slug, p.Name, p.IssuerURL, p.ClientID, p.ClientSecret, p.Scopes,
		p.AuthorizationEndpoint, p.TokenEndpoint, p.UserInfoEndpoint, p.JWKSURI,
		p.UsernameClaim, p.EmailClaim, p.NameClaim, string(p.DefaultRole), boolToInt(p.AutoCreateUsers),
		marshalJSON(p.AllowedDomains), boolToInt(p.Enabled), formatTime(p.CreatedAt), formatTime(p.UpdatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return p, domain.ConflictError("OIDC provider slug already exists", map[string]any{"slug": p.Slug})
		}
		return p, err
	}
	return p, nil
}

func (s *Store) UpdateOIDCProvider(ctx context.Context, p domain.OIDCProvider) (domain.OIDCProvider, error) {
	p.UpdatedAt = s.clock.Now()
	if p.AllowedDomains == nil {
		p.AllowedDomains = []string{}
	}
	res, err := s.writeDB.ExecContext(ctx, `
		UPDATE oidc_providers
		SET slug = ?, name = ?, issuer_url = ?, client_id = ?, client_secret_enc = ?, scopes = ?,
		    authorization_endpoint = ?, token_endpoint = ?, userinfo_endpoint = ?, jwks_uri = ?,
		    username_claim = ?, email_claim = ?, name_claim = ?, default_role = ?, auto_create_users = ?,
		    allowed_domains_json = ?, enabled = ?, updated_at = ?
		WHERE id = ?
	`,
		p.Slug, p.Name, p.IssuerURL, p.ClientID, p.ClientSecret, p.Scopes,
		p.AuthorizationEndpoint, p.TokenEndpoint, p.UserInfoEndpoint, p.JWKSURI,
		p.UsernameClaim, p.EmailClaim, p.NameClaim, string(p.DefaultRole), boolToInt(p.AutoCreateUsers),
		marshalJSON(p.AllowedDomains), boolToInt(p.Enabled), formatTime(p.UpdatedAt), p.ID,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return p, domain.ConflictError("OIDC provider slug already exists", map[string]any{"slug": p.Slug})
		}
		return p, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return p, domain.NotFoundError("oidc_provider", p.ID)
	}
	return p, nil
}

func (s *Store) DeleteOIDCProvider(ctx context.Context, id string) error {
	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM oidc_providers WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.NotFoundError("oidc_provider", id)
	}
	return nil
}

func (s *Store) GetOIDCProvider(ctx context.Context, id string) (domain.OIDCProvider, error) {
	p, err := scanOIDCProviderRow(s.readDB.QueryRowContext(ctx, selectOIDCProviderSQL+" WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, domain.NotFoundError("oidc_provider", id)
	}
	return p, err
}

func (s *Store) GetOIDCProviderBySlug(ctx context.Context, slug string) (domain.OIDCProvider, error) {
	p, err := scanOIDCProviderRow(s.readDB.QueryRowContext(ctx, selectOIDCProviderSQL+" WHERE slug = ?", slug))
	if errors.Is(err, sql.ErrNoRows) {
		return p, domain.NotFoundError("oidc_provider", slug)
	}
	return p, err
}

func (s *Store) ListOIDCProviders(ctx context.Context, onlyEnabled bool) ([]domain.OIDCProvider, error) {
	q := selectOIDCProviderSQL
	if onlyEnabled {
		q += " WHERE enabled = 1"
	}
	q += " ORDER BY name ASC"
	rows, err := s.readDB.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.OIDCProvider, 0)
	for rows.Next() {
		p, err := scanOIDCProviderRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func (s *Store) GetUserByOIDCIdentity(ctx context.Context, providerID, subject string) (domain.User, error) {
	return s.scanUser(s.readDB.QueryRowContext(ctx, `
		SELECT u.id, u.username, u.email, u.display_name, u.avatar_url, u.password_hash, u.role, u.enabled, u.last_login_at, u.created_at, u.updated_at
		FROM user_oidc_identities i
		JOIN users u ON u.id = i.user_id
		WHERE i.provider_id = ? AND i.subject = ?
	`, providerID, subject))
}

func (s *Store) UpsertUserOIDCIdentity(ctx context.Context, userID, providerID, subject, email string) error {
	now := formatTime(s.clock.Now())
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO user_oidc_identities (id, user_id, provider_id, subject, email, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(provider_id, subject) DO UPDATE SET
			user_id = excluded.user_id,
			email = excluded.email,
			updated_at = excluded.updated_at
	`, domain.NewID("oid"), userID, providerID, subject, email, now, now)
	return err
}

// ---------------------------------------------------------------------------
// Transactional Config Import Helpers
// ---------------------------------------------------------------------------

// ImportActionSpec describes one rule action with symbolic references resolved inside RunImportTx.
type ImportActionSpec struct {
	Action              domain.RuleAction
	ChannelName         string
	FallbackChannelName string
	TemplateKey         string
}

// ImportRuleSpec describes one rule with symbolic watch source / action references resolved inside RunImportTx.
type ImportRuleSpec struct {
	Rule            domain.Rule
	WatchSourceName string
	Actions         []ImportActionSpec
}

// ImportTxRequest carries pre-validated resources to upsert atomically inside one SQLite transaction.
type ImportTxRequest struct {
	ExpectedRevision *int64
	WatchSources     []domain.WatchSource
	Channels         []domain.Channel
	Templates        []domain.ContentTemplate
	Rules            []ImportRuleSpec
	AppSettings      map[string]map[string]any
}

// ImportTxResult reports exact created/updated counts committed by RunImportTx.
type ImportTxResult struct {
	Created map[string]int
	Updated map[string]int
}

// RunImportTx atomically upserts watch sources, channels, templates (including modified builtins and format_config),
// rules with actions, and app settings inside a single SQLite write transaction.
func (s *Store) RunImportTx(ctx context.Context, actor string, req ImportTxRequest) (ImportTxResult, error) {
	res := ImportTxResult{
		Created: map[string]int{"watch_sources": 0, "channels": 0, "templates": 0, "rules": 0},
		Updated: map[string]int{"watch_sources": 0, "channels": 0, "templates": 0, "rules": 0},
	}

	now := s.clock.Now()
	nowStr := formatTime(now)

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()
	if req.ExpectedRevision != nil {
		var n int64
		if e := tx.QueryRowContext(ctx, "SELECT revision FROM config_revision WHERE id=1").Scan(&n); e != nil {
			return res, e
		}
		if n != *req.ExpectedRevision {
			return res, domain.ConflictError("configuration changed before commit; run diff again", nil)
		}
	}

	wsIDByName := make(map[string]string)
	if rows, qErr := tx.QueryContext(ctx, `SELECT id, name FROM watch_sources`); qErr == nil {
		for rows.Next() {
			var id, name string
			if rows.Scan(&id, &name) == nil {
				wsIDByName[name] = id
			}
		}
		_ = rows.Close()
	}

	chIDByName := make(map[string]string)
	if rows, qErr := tx.QueryContext(ctx, `SELECT id, name FROM channels`); qErr == nil {
		for rows.Next() {
			var id, name string
			if rows.Scan(&id, &name) == nil {
				chIDByName[name] = id
			}
		}
		_ = rows.Close()
	}

	tplIDByKey := make(map[string]string)
	if rows, qErr := tx.QueryContext(ctx, `SELECT id, key FROM content_templates`); qErr == nil {
		for rows.Next() {
			var id, key string
			if rows.Scan(&id, &key) == nil {
				tplIDByKey[key] = id
			}
		}
		_ = rows.Close()
	}

	ruleIDByName := make(map[string]string)
	if rows, qErr := tx.QueryContext(ctx, `SELECT id, name FROM rules`); qErr == nil {
		for rows.Next() {
			var id, name string
			if rows.Scan(&id, &name) == nil {
				ruleIDByName[name] = id
			}
		}
		_ = rows.Close()
	}

	// 1. Watch sources
	for _, src := range req.WatchSources {
		if len(src.IncludeGlobs) == 0 {
			src.IncludeGlobs = []string{"*"}
		}
		if src.ExcludeGlobs == nil {
			src.ExcludeGlobs = []string{}
		}
		src.Events = normalizeWatchEvents(src.Events)
		if src.SettleSeconds <= 0 {
			src.SettleSeconds = 5
		}
		if existingID, exists := wsIDByName[src.Name]; exists {
			if _, err := tx.ExecContext(ctx, `
				UPDATE watch_sources
				SET path = ?, recursive = ?, include_globs = ?, exclude_globs = ?,
				    events = ?, ignore_hidden = ?, settle_seconds = ?, enabled = ?, updated_at = ?
				WHERE id = ?
			`, src.Path, boolToInt(src.Recursive), marshalJSON(src.IncludeGlobs), marshalJSON(src.ExcludeGlobs),
				marshalJSON(src.Events), boolToInt(src.IgnoreHidden), src.SettleSeconds, boolToInt(src.Enabled), nowStr, existingID); err != nil {
				return res, err
			}
			res.Updated["watch_sources"]++
		} else {
			id := domain.NewID("src")
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO watch_sources (
					id, name, path, recursive, include_globs, exclude_globs, events,
					ignore_hidden, settle_seconds, enabled, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, id, src.Name, src.Path, boolToInt(src.Recursive), marshalJSON(src.IncludeGlobs), marshalJSON(src.ExcludeGlobs),
				marshalJSON(src.Events), boolToInt(src.IgnoreHidden), src.SettleSeconds, boolToInt(src.Enabled), nowStr, nowStr); err != nil {
				return res, err
			}
			wsIDByName[src.Name] = id
			res.Created["watch_sources"]++
		}
	}

	// 2. Channels
	for _, ch := range req.Channels {
		if ch.Category == "" {
			ch.Category = ch.Driver.Category()
		}
		if existingID, exists := chIDByName[ch.Name]; exists {
			if ch.IsDefault {
				_, _ = tx.ExecContext(ctx, `UPDATE channels SET is_default = 0 WHERE category = ? AND id != ?`, string(ch.Category), existingID)
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE channels
				SET enabled = ?, is_default = ?, config_json = ?, rate_limit_per_min = ?, updated_at = ?
				WHERE id = ?
			`, boolToInt(ch.Enabled), boolToInt(ch.IsDefault), marshalJSON(ch.Config), ch.RateLimitPerMinute, nowStr, existingID); err != nil {
				return res, err
			}
			res.Updated["channels"]++
		} else {
			id := domain.NewID("chn")
			if ch.IsDefault {
				_, _ = tx.ExecContext(ctx, `UPDATE channels SET is_default = 0 WHERE category = ?`, string(ch.Category))
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO channels (
					id, name, category, driver, enabled, is_default, config_json,
					rate_limit_per_min, consecutive_failures, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
			`, id, ch.Name, string(ch.Category), string(ch.Driver), boolToInt(ch.Enabled), boolToInt(ch.IsDefault),
				marshalJSON(ch.Config), ch.RateLimitPerMinute, nowStr, nowStr); err != nil {
				return res, err
			}
			chIDByName[ch.Name] = id
			res.Created["channels"]++
		}
	}

	// 3. Templates (preserves format_config and updates modified builtins too)
	for _, tpl := range req.Templates {
		if tpl.Theme == "" {
			tpl.Theme = "clean"
		}
		if tpl.FormatConfig == nil {
			tpl.FormatConfig = map[string]any{}
		}
		if existingID, exists := tplIDByKey[tpl.Key]; exists {
			var curVer int
			if err := tx.QueryRowContext(ctx, `SELECT version FROM content_templates WHERE id = ?`, existingID).Scan(&curVer); err != nil {
				return res, err
			}
			nextVer := curVer + 1
			tpl.ID = existingID
			tpl.Version = nextVer
			tpl.UpdatedAt = now
			if _, err := tx.ExecContext(ctx, `
				UPDATE content_templates
				SET name = ?, mode = ?, theme = ?, subject_tpl = ?, blocks_json = ?,
				    markdown_tpl = ?, html_tpl = ?, text_tpl = ?, json_tpl = ?, format_config_json = ?,
				    enabled = ?, version = ?, updated_at = ?
				WHERE id = ?
			`, tpl.Name, string(tpl.Mode), tpl.Theme, tpl.SubjectTpl, marshalJSON(tpl.Blocks),
				tpl.MarkdownTpl, tpl.HTMLTpl, tpl.TextTpl, tpl.JSONTpl, marshalJSON(tpl.FormatConfig),
				boolToInt(tpl.Enabled), nextVer, nowStr, existingID); err != nil {
				return res, err
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO template_revisions (id, template_id, version, snapshot_json, created_by, created_at)
				VALUES (?, ?, ?, ?, ?, ?)
			`, domain.NewID("rev"), existingID, nextVer, marshalJSON(tpl), actor, nowStr); err != nil {
				return res, err
			}
			res.Updated["templates"]++
		} else {
			id := domain.NewID("tpl")
			tpl.ID = id
			tpl.Version = 1
			tpl.CreatedAt = now
			tpl.UpdatedAt = now
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO content_templates (
					id, key, name, category, mode, theme, subject_tpl, blocks_json,
					markdown_tpl, html_tpl, text_tpl, json_tpl, format_config_json, is_builtin, enabled, version,
					created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, id, tpl.Key, tpl.Name, string(tpl.Category), string(tpl.Mode), tpl.Theme,
				tpl.SubjectTpl, marshalJSON(tpl.Blocks), tpl.MarkdownTpl, tpl.HTMLTpl, tpl.TextTpl, tpl.JSONTpl,
				marshalJSON(tpl.FormatConfig), boolToInt(tpl.IsBuiltin), boolToInt(tpl.Enabled), 1, nowStr, nowStr); err != nil {
				return res, err
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO template_revisions (id, template_id, version, snapshot_json, created_by, created_at)
				VALUES (?, ?, ?, ?, ?, ?)
			`, domain.NewID("rev"), id, 1, marshalJSON(tpl), actor, nowStr); err != nil {
				return res, err
			}
			tplIDByKey[tpl.Key] = id
			res.Created["templates"]++
		}
	}

	// 4. Rules & Actions
	for _, spec := range req.Rules {
		r := spec.Rule
		if r.Timezone == "" {
			r.Timezone = "UTC"
		}
		if r.AutoPauseThreshold <= 0 {
			r.AutoPauseThreshold = 3
		}
		if r.Variables == nil {
			r.Variables = map[string]any{}
		}
		if spec.WatchSourceName != "" {
			if wsID, ok := wsIDByName[spec.WatchSourceName]; ok {
				r.WatchSourceID = &wsID
			}
		}

		var ruleID string
		if existingID, exists := ruleIDByName[r.Name]; exists {
			ruleID = existingID
			if _, err := tx.ExecContext(ctx, `
				UPDATE rules
				SET description = ?, enabled = ?, trigger_kind = ?, watch_source_id = ?, path_pattern = ?,
				    cron_expression = ?, timezone = ?, variables_json = ?, priority = ?,
				    auto_pause_enabled = ?, auto_pause_threshold = ?, next_run_at = ?, updated_at = ?
				WHERE id = ?
			`, r.Description, boolToInt(r.Enabled), string(r.TriggerKind), r.WatchSourceID, r.PathPattern,
				r.CronExpression, r.Timezone, marshalJSON(r.Variables), r.Priority,
				boolToInt(r.AutoPauseEnabled), r.AutoPauseThreshold, formatTimePtr(r.NextRunAt), nowStr, ruleID); err != nil {
				return res, err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM rule_actions WHERE rule_id = ?`, ruleID); err != nil {
				return res, err
			}
			res.Updated["rules"]++
		} else {
			ruleID = domain.NewID("rul")
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO rules (
					id, name, description, enabled, trigger_kind, watch_source_id, path_pattern,
					cron_expression, timezone, variables_json, priority,
					auto_pause_enabled, auto_pause_threshold, next_run_at, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, ruleID, r.Name, r.Description, boolToInt(r.Enabled), string(r.TriggerKind), r.WatchSourceID, r.PathPattern,
				r.CronExpression, r.Timezone, marshalJSON(r.Variables), r.Priority,
				boolToInt(r.AutoPauseEnabled), r.AutoPauseThreshold, formatTimePtr(r.NextRunAt), nowStr, nowStr); err != nil {
				return res, err
			}
			ruleIDByName[r.Name] = ruleID
			res.Created["rules"]++
		}

		for idx, actSpec := range spec.Actions {
			a := actSpec.Action
			if actSpec.ChannelName != "" {
				if cid, ok := chIDByName[actSpec.ChannelName]; ok {
					a.ChannelID = cid
				}
			}
			if actSpec.FallbackChannelName != "" {
				if cid, ok := chIDByName[actSpec.FallbackChannelName]; ok {
					fb := cid
					a.FallbackChannelID = &fb
				}
			}
			if actSpec.TemplateKey != "" {
				if tid, ok := tplIDByKey[actSpec.TemplateKey]; ok {
					t := tid
					a.TemplateID = &t
				}
			}
			if a.ChannelID == "" {
				return res, domain.ValidationError("rule action references unknown channel", map[string]any{"rule": r.Name, "channel": actSpec.ChannelName})
			}
			if a.TargetConfig == nil {
				a.TargetConfig = map[string]any{}
			}
			if a.AttachmentRules == nil {
				a.AttachmentRules = []domain.AttachmentRule{}
			}
			var retryJSON sql.NullString
			if a.RetryPolicy != nil {
				retryJSON = sql.NullString{String: marshalJSON(a.RetryPolicy), Valid: true}
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO rule_actions (
					id, rule_id, position, name, enabled, channel_id, fallback_channel_id,
					template_id, target_config_json, attachment_rules_json, retry_policy_json,
					created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, domain.NewID("act"), ruleID, idx, a.Name, boolToInt(a.Enabled), a.ChannelID, a.FallbackChannelID,
				a.TemplateID, marshalJSON(a.TargetConfig), marshalJSON(a.AttachmentRules), retryJSON, nowStr, nowStr); err != nil {
				return res, err
			}
		}
	}

	// 5. App settings
	for key, val := range req.AppSettings {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO app_settings (key, value_json, updated_at)
			VALUES (?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at
		`, key, marshalJSON(val), nowStr); err != nil {
			return res, err
		}
	}

	if err := tx.Commit(); err != nil {
		return res, err
	}
	return res, nil
}
