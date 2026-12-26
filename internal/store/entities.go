package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

func normalizeWatchEvents(events []string) []string {
	seen := make(map[string]struct{}, 2)
	out := make([]string, 0, 2)
	for _, ev := range events {
		switch strings.ToLower(strings.TrimSpace(ev)) {
		case "created", "moved":
			if _, ok := seen["created"]; !ok {
				seen["created"] = struct{}{}
				out = append(out, "created")
			}
		case "modified":
			if _, ok := seen["modified"]; !ok {
				seen["modified"] = struct{}{}
				out = append(out, "modified")
			}
		}
	}
	if len(out) == 0 {
		return []string{"created", "modified"}
	}
	return out
}

// ---------------------------------------------------------------------------
// WatchSources
// ---------------------------------------------------------------------------

func (s *Store) CreateWatchSource(ctx context.Context, src domain.WatchSource) (domain.WatchSource, error) {
	now := s.clock.Now()
	if src.ID == "" {
		src.ID = domain.NewID("src")
	}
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
	src.CreatedAt = now
	src.UpdatedAt = now

	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO watch_sources (
			id, name, path, recursive, include_globs, exclude_globs, events,
			ignore_hidden, settle_seconds, enabled, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		src.ID, src.Name, src.Path, boolToInt(src.Recursive),
		marshalJSON(src.IncludeGlobs), marshalJSON(src.ExcludeGlobs), marshalJSON(src.Events),
		boolToInt(src.IgnoreHidden), src.SettleSeconds, boolToInt(src.Enabled),
		formatTime(src.CreatedAt), formatTime(src.UpdatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return src, domain.ConflictError("watch source name already exists", map[string]any{"name": src.Name})
		}
		return src, err
	}
	return src, nil
}

func (s *Store) UpdateWatchSource(ctx context.Context, src domain.WatchSource) (domain.WatchSource, error) {
	src.UpdatedAt = s.clock.Now()
	res, err := s.writeDB.ExecContext(ctx, `
		UPDATE watch_sources
		SET name = ?, path = ?, recursive = ?, include_globs = ?, exclude_globs = ?,
		    events = ?, ignore_hidden = ?, settle_seconds = ?, enabled = ?, updated_at = ?
		WHERE id = ?
	`,
		src.Name, src.Path, boolToInt(src.Recursive),
		marshalJSON(src.IncludeGlobs), marshalJSON(src.ExcludeGlobs), marshalJSON(src.Events),
		boolToInt(src.IgnoreHidden), src.SettleSeconds, boolToInt(src.Enabled),
		formatTime(src.UpdatedAt), src.ID,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return src, domain.ConflictError("watch source name already exists", map[string]any{"name": src.Name})
		}
		return src, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return src, domain.NotFoundError("watch_source", src.ID)
	}
	return src, nil
}

func (s *Store) DeleteWatchSource(ctx context.Context, id string) error {
	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM watch_sources WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.NotFoundError("watch_source", id)
	}
	return nil
}

func (s *Store) GetWatchSource(ctx context.Context, id string) (domain.WatchSource, error) {
	var src domain.WatchSource
	var rec, ign, en int
	var inc, exc, ev, created, updated string
	var lastRec sql.NullString
	err := s.readDB.QueryRowContext(ctx, `
		SELECT id, name, path, recursive, include_globs, exclude_globs, events,
		       ignore_hidden, settle_seconds, enabled, last_reconciled_at, created_at, updated_at
		FROM watch_sources WHERE id = ?
	`, id).Scan(&src.ID, &src.Name, &src.Path, &rec, &inc, &exc, &ev, &ign, &src.SettleSeconds, &en, &lastRec, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return src, domain.NotFoundError("watch_source", id)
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

func (s *Store) ListWatchSources(ctx context.Context) ([]domain.WatchSource, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, name, path, recursive, include_globs, exclude_globs, events,
		       ignore_hidden, settle_seconds, enabled, last_reconciled_at, created_at, updated_at
		FROM watch_sources ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.WatchSource, 0)
	for rows.Next() {
		var src domain.WatchSource
		var rec, ign, en int
		var inc, exc, ev, created, updated string
		var lastRec sql.NullString
		if err := rows.Scan(&src.ID, &src.Name, &src.Path, &rec, &inc, &exc, &ev, &ign, &src.SettleSeconds, &en, &lastRec, &created, &updated); err != nil {
			return nil, err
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
		items = append(items, src)
	}
	return items, rows.Err()
}

// ---------------------------------------------------------------------------
// Channels (Unified outbound destinations)
// ---------------------------------------------------------------------------

func (s *Store) CreateChannel(ctx context.Context, ch domain.Channel) (domain.Channel, error) {
	now := s.clock.Now()
	if ch.ID == "" {
		ch.ID = domain.NewID("chn")
	}
	if ch.Category == "" {
		ch.Category = ch.Driver.Category()
	}
	ch.CreatedAt = now
	ch.UpdatedAt = now

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return ch, err
	}
	defer func() { _ = tx.Rollback() }()

	if ch.IsDefault {
		_, _ = tx.ExecContext(ctx, `UPDATE channels SET is_default = 0 WHERE category = ?`, string(ch.Category))
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO channels (
			id, name, category, driver, enabled, is_default, config_json,
			rate_limit_per_min, consecutive_failures, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
	`,
		ch.ID, ch.Name, string(ch.Category), string(ch.Driver), boolToInt(ch.Enabled),
		boolToInt(ch.IsDefault), marshalJSON(ch.Config), ch.RateLimitPerMinute,
		formatTime(ch.CreatedAt), formatTime(ch.UpdatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return ch, domain.ConflictError("channel name already exists", map[string]any{"name": ch.Name})
		}
		return ch, err
	}
	if err := tx.Commit(); err != nil {
		return ch, err
	}
	return ch, nil
}

func (s *Store) UpdateChannel(ctx context.Context, ch domain.Channel) (domain.Channel, error) {
	ch.UpdatedAt = s.clock.Now()
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return ch, err
	}
	defer func() { _ = tx.Rollback() }()

	if ch.IsDefault {
		_, _ = tx.ExecContext(ctx, `UPDATE channels SET is_default = 0 WHERE category = ? AND id != ?`, string(ch.Category), ch.ID)
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE channels
		SET name = ?, enabled = ?, is_default = ?, config_json = ?,
		    rate_limit_per_min = ?, updated_at = ?
		WHERE id = ?
	`,
		ch.Name, boolToInt(ch.Enabled), boolToInt(ch.IsDefault),
		marshalJSON(ch.Config), ch.RateLimitPerMinute, formatTime(ch.UpdatedAt), ch.ID,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return ch, domain.ConflictError("channel name already exists", map[string]any{"name": ch.Name})
		}
		return ch, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ch, domain.NotFoundError("channel", ch.ID)
	}
	if err := tx.Commit(); err != nil {
		return ch, err
	}
	return ch, nil
}

func (s *Store) DeleteChannel(ctx context.Context, id string) error {
	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM channels WHERE id = ?`, id)
	if err != nil {
		if isForeignKeyErr(err) {
			return domain.ConflictError("channel is still referenced by active rule actions", map[string]any{"channel_id": id})
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.NotFoundError("channel", id)
	}
	return nil
}

func (s *Store) RecordChannelHealth(ctx context.Context, id string, succeeded bool, errCode, errMsg string) error {
	now := formatTime(s.clock.Now())
	if succeeded {
		_, err := s.writeDB.ExecContext(ctx, `
			UPDATE channels
			SET consecutive_failures = 0, last_success_at = ?,
			    last_error_code = '', last_error_message = '', updated_at = ?
			WHERE id = ?
		`, now, now, id)
		return err
	}
	if len(errMsg) > 500 {
		errMsg = errMsg[:500]
	}
	_, err := s.writeDB.ExecContext(ctx, `
		UPDATE channels
		SET consecutive_failures = consecutive_failures + 1, last_failure_at = ?,
		    last_error_code = ?, last_error_message = ?, updated_at = ?
		WHERE id = ?
	`, now, errCode, errMsg, now, id)
	return err
}

func scanChannelRow(row interface{ Scan(dest ...any) error }) (domain.Channel, error) {
	var ch domain.Channel
	var cat, drv, cfgJSON, created, updated string
	var en, def int
	var lastSucc, lastFail sql.NullString
	err := row.Scan(
		&ch.ID, &ch.Name, &cat, &drv, &en, &def, &cfgJSON, &ch.RateLimitPerMinute,
		&ch.ConsecutiveFailures, &lastSucc, &lastFail, &ch.LastErrorCode, &ch.LastErrorMessage,
		&created, &updated,
	)
	if err != nil {
		return ch, err
	}
	ch.Category = domain.ChannelCategory(cat)
	ch.Driver = domain.ChannelDriver(drv)
	ch.Enabled = en != 0
	ch.IsDefault = def != 0
	ch.Config = unmarshalJSON(cfgJSON, map[string]any{})
	ch.LastSuccessAt = parseTimePtr(lastSucc)
	ch.LastFailureAt = parseTimePtr(lastFail)
	ch.CreatedAt = parseTime(created)
	ch.UpdatedAt = parseTime(updated)
	return ch, nil
}

const selectChannelSQL = `
	SELECT id, name, category, driver, enabled, is_default, config_json, rate_limit_per_min,
	       consecutive_failures, last_success_at, last_failure_at, last_error_code, last_error_message,
	       created_at, updated_at
	FROM channels`

func (s *Store) GetChannel(ctx context.Context, id string) (domain.Channel, error) {
	ch, err := scanChannelRow(s.readDB.QueryRowContext(ctx, selectChannelSQL+" WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return ch, domain.NotFoundError("channel", id)
	}
	return ch, err
}

func (s *Store) ListChannels(ctx context.Context, category string) ([]domain.Channel, error) {
	q := selectChannelSQL
	var args []any
	if category != "" {
		q += " WHERE category = ?"
		args = append(args, category)
	}
	q += " ORDER BY is_default DESC, created_at DESC"
	rows, err := s.readDB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.Channel, 0)
	for rows.Next() {
		ch, scanErr := scanChannelRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, ch)
	}
	return items, rows.Err()
}

// ---------------------------------------------------------------------------
// Content Templates + Revisions
// ---------------------------------------------------------------------------

func (s *Store) CreateTemplate(ctx context.Context, tpl domain.ContentTemplate, actor string) (domain.ContentTemplate, error) {
	now := s.clock.Now()
	if tpl.ID == "" {
		tpl.ID = domain.NewID("tpl")
	}
	if tpl.Theme == "" {
		tpl.Theme = "clean"
	}
	if tpl.Version <= 0 {
		tpl.Version = 1
	}
	if tpl.FormatConfig == nil {
		tpl.FormatConfig = map[string]any{}
	}
	tpl.CreatedAt = now
	tpl.UpdatedAt = now

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return tpl, err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO content_templates (
			id, key, name, category, mode, theme, subject_tpl, blocks_json,
			markdown_tpl, html_tpl, text_tpl, json_tpl, format_config_json, is_builtin, enabled, version,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		tpl.ID, tpl.Key, tpl.Name, string(tpl.Category), string(tpl.Mode), tpl.Theme,
		tpl.SubjectTpl, marshalJSON(tpl.Blocks), tpl.MarkdownTpl, tpl.HTMLTpl, tpl.TextTpl, tpl.JSONTpl,
		marshalJSON(tpl.FormatConfig), boolToInt(tpl.IsBuiltin), boolToInt(tpl.Enabled), tpl.Version,
		formatTime(tpl.CreatedAt), formatTime(tpl.UpdatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return tpl, domain.ConflictError("template key already exists", map[string]any{"key": tpl.Key})
		}
		return tpl, err
	}

	if _, err = tx.ExecContext(ctx, `
		INSERT INTO template_revisions (id, template_id, version, snapshot_json, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, domain.NewID("rev"), tpl.ID, tpl.Version, marshalJSON(tpl), actor, formatTime(now)); err != nil {
		return tpl, err
	}

	if err := tx.Commit(); err != nil {
		return tpl, err
	}
	return tpl, nil
}

func (s *Store) UpdateTemplate(ctx context.Context, tpl domain.ContentTemplate, actor string) (domain.ContentTemplate, error) {
	now := s.clock.Now()
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return tpl, err
	}
	defer func() { _ = tx.Rollback() }()

	var (
		curKey       string
		curCategory  string
		curIsBuiltin int
		curCreatedAt string
		curVersion   int
	)
	if err := tx.QueryRowContext(ctx, `
		SELECT key, category, is_builtin, created_at, version FROM content_templates WHERE id = ?
	`, tpl.ID).Scan(&curKey, &curCategory, &curIsBuiltin, &curCreatedAt, &curVersion); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return tpl, domain.NotFoundError("template", tpl.ID)
		}
		return tpl, err
	}
	if tpl.Version > 0 && tpl.Version != curVersion {
		return tpl, domain.ConflictError("template was modified by another session; reload before saving", map[string]any{
			"expected_version": tpl.Version,
			"current_version":  curVersion,
		})
	}
	tpl.Key = curKey
	tpl.Category = domain.ChannelCategory(curCategory)
	tpl.IsBuiltin = curIsBuiltin != 0
	tpl.CreatedAt = parseTime(curCreatedAt)
	if tpl.Theme == "" {
		tpl.Theme = "clean"
	}
	if tpl.FormatConfig == nil {
		tpl.FormatConfig = map[string]any{}
	}
	tpl.Version = curVersion + 1
	tpl.UpdatedAt = now

	_, err = tx.ExecContext(ctx, `
		UPDATE content_templates
		SET name = ?, mode = ?, theme = ?, subject_tpl = ?, blocks_json = ?,
		    markdown_tpl = ?, html_tpl = ?, text_tpl = ?, json_tpl = ?, format_config_json = ?,
		    enabled = ?, version = ?, updated_at = ?
		WHERE id = ?
	`,
		tpl.Name, string(tpl.Mode), tpl.Theme, tpl.SubjectTpl, marshalJSON(tpl.Blocks),
		tpl.MarkdownTpl, tpl.HTMLTpl, tpl.TextTpl, tpl.JSONTpl, marshalJSON(tpl.FormatConfig),
		boolToInt(tpl.Enabled), tpl.Version, formatTime(tpl.UpdatedAt), tpl.ID,
	)
	if err != nil {
		return tpl, err
	}

	if _, err = tx.ExecContext(ctx, `
		INSERT INTO template_revisions (id, template_id, version, snapshot_json, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, domain.NewID("rev"), tpl.ID, tpl.Version, marshalJSON(tpl), actor, formatTime(now)); err != nil {
		return tpl, err
	}

	if err := tx.Commit(); err != nil {
		return tpl, err
	}
	return tpl, nil
}

func (s *Store) DeleteTemplate(ctx context.Context, id string) error {
	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM content_templates WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.NotFoundError("template", id)
	}
	return nil
}

const selectTemplateSQL = `
	SELECT id, key, name, category, mode, theme, subject_tpl, blocks_json,
	       markdown_tpl, html_tpl, text_tpl, json_tpl, format_config_json, is_builtin, enabled, version,
	       created_at, updated_at
	FROM content_templates`

func scanTemplateRow(row interface{ Scan(dest ...any) error }) (domain.ContentTemplate, error) {
	var t domain.ContentTemplate
	var cat, mode, blocksJSON, formatCfgJSON, created, updated string
	var builtin, en int
	err := row.Scan(
		&t.ID, &t.Key, &t.Name, &cat, &mode, &t.Theme, &t.SubjectTpl, &blocksJSON,
		&t.MarkdownTpl, &t.HTMLTpl, &t.TextTpl, &t.JSONTpl, &formatCfgJSON, &builtin, &en, &t.Version,
		&created, &updated,
	)
	if err != nil {
		return t, err
	}
	t.Category = domain.ChannelCategory(cat)
	t.Mode = domain.TemplateMode(mode)
	t.Blocks = unmarshalJSON(blocksJSON, []domain.ContentBlock{})
	t.FormatConfig = unmarshalJSON(formatCfgJSON, map[string]any{})
	t.IsBuiltin = builtin != 0
	t.Enabled = en != 0
	t.CreatedAt = parseTime(created)
	t.UpdatedAt = parseTime(updated)
	return t, nil
}

func (s *Store) GetTemplate(ctx context.Context, id string) (domain.ContentTemplate, error) {
	t, err := scanTemplateRow(s.readDB.QueryRowContext(ctx, selectTemplateSQL+" WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return t, domain.NotFoundError("template", id)
	}
	return t, err
}

func (s *Store) ListTemplates(ctx context.Context, category string) ([]domain.ContentTemplate, error) {
	q := selectTemplateSQL
	var args []any
	if category != "" {
		q += " WHERE category = ?"
		args = append(args, category)
	}
	q += " ORDER BY is_builtin DESC, updated_at DESC"
	rows, err := s.readDB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.ContentTemplate, 0)
	for rows.Next() {
		t, scanErr := scanTemplateRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, t)
	}
	return items, rows.Err()
}

// ---------------------------------------------------------------------------
// Rules + Fan-out Actions
// ---------------------------------------------------------------------------

func (s *Store) CreateRule(ctx context.Context, r domain.Rule) (domain.Rule, error) {
	now := s.clock.Now()
	if r.ID == "" {
		r.ID = domain.NewID("rul")
	}
	if r.Timezone == "" {
		r.Timezone = "UTC"
	}
	if r.AutoPauseThreshold <= 0 {
		r.AutoPauseThreshold = 3
	}
	if r.Variables == nil {
		r.Variables = map[string]any{}
	}
	r.CreatedAt = now
	r.UpdatedAt = now

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO rules (
			id, name, description, enabled, trigger_kind, watch_source_id, path_pattern,
			cron_expression, timezone, variables_json, priority,
			auto_pause_enabled, auto_pause_threshold, next_run_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		r.ID, r.Name, r.Description, boolToInt(r.Enabled), string(r.TriggerKind),
		r.WatchSourceID, r.PathPattern, r.CronExpression, r.Timezone, marshalJSON(r.Variables),
		r.Priority, boolToInt(r.AutoPauseEnabled), r.AutoPauseThreshold,
		formatTimePtr(r.NextRunAt), formatTime(r.CreatedAt), formatTime(r.UpdatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return r, domain.ConflictError("rule name already exists", map[string]any{"name": r.Name})
		}
		return r, err
	}

	for i := range r.Actions {
		a := &r.Actions[i]
		if a.ID == "" {
			a.ID = domain.NewID("act")
		}
		a.RuleID = r.ID
		a.Position = i
		a.CreatedAt = now
		a.UpdatedAt = now
		if err := insertActionTx(ctx, tx, *a); err != nil {
			return r, err
		}
	}

	if err := tx.Commit(); err != nil {
		return r, err
	}
	return r, nil
}

func (s *Store) UpdateRule(ctx context.Context, r domain.Rule) (domain.Rule, error) {
	now := s.clock.Now()
	r.UpdatedAt = now

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer func() { _ = tx.Rollback() }()

	// Re-enabling a previously auto-paused rule explicitly clears pause markers and resets failure counter.
	if r.Enabled {
		r.AutoPausedAt = nil
		r.AutoPauseReason = ""
		r.ConsecutiveFailures = 0
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE rules
		SET name = ?, description = ?, enabled = ?, trigger_kind = ?, watch_source_id = ?,
		    path_pattern = ?, cron_expression = ?, timezone = ?, variables_json = ?,
		    priority = ?, auto_pause_enabled = ?, auto_pause_threshold = ?,
		    auto_paused_at = ?, auto_pause_reason = ?, consecutive_failures = ?,
		    next_run_at = ?, updated_at = ?
		WHERE id = ?
	`,
		r.Name, r.Description, boolToInt(r.Enabled), string(r.TriggerKind), r.WatchSourceID,
		r.PathPattern, r.CronExpression, r.Timezone, marshalJSON(r.Variables),
		r.Priority, boolToInt(r.AutoPauseEnabled), r.AutoPauseThreshold,
		formatTimePtr(r.AutoPausedAt), r.AutoPauseReason, r.ConsecutiveFailures,
		formatTimePtr(r.NextRunAt), formatTime(r.UpdatedAt), r.ID,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return r, domain.ConflictError("rule name already exists", map[string]any{"name": r.Name})
		}
		return r, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return r, domain.NotFoundError("rule", r.ID)
	}

	if r.Actions != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM rule_actions WHERE rule_id = ?`, r.ID); err != nil {
			return r, err
		}
		for i := range r.Actions {
			a := &r.Actions[i]
			if a.ID == "" {
				a.ID = domain.NewID("act")
			}
			a.RuleID = r.ID
			a.Position = i
			if a.CreatedAt.IsZero() {
				a.CreatedAt = now
			}
			a.UpdatedAt = now
			if err := insertActionTx(ctx, tx, *a); err != nil {
				return r, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return r, err
	}
	return r, nil
}

func (s *Store) UpdateRuleNextRun(ctx context.Context, ruleID string, nextRun *time.Time) error {
	_, err := s.writeDB.ExecContext(ctx, `
		UPDATE rules SET next_run_at = ?, updated_at = ? WHERE id = ?
	`, formatTimePtr(nextRun), formatTime(s.clock.Now()), ruleID)
	return err
}

func (s *Store) DeleteRule(ctx context.Context, id string) error {
	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM rules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.NotFoundError("rule", id)
	}
	return nil
}

func insertActionTx(ctx context.Context, tx *sql.Tx, a domain.RuleAction) error {
	var retryJSON sql.NullString
	if a.RetryPolicy != nil {
		retryJSON = sql.NullString{String: marshalJSON(a.RetryPolicy), Valid: true}
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO rule_actions (
			id, rule_id, position, name, enabled, channel_id, fallback_channel_id,
			template_id, target_config_json, attachment_rules_json, retry_policy_json,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		a.ID, a.RuleID, a.Position, a.Name, boolToInt(a.Enabled), a.ChannelID,
		a.FallbackChannelID, a.TemplateID, marshalJSON(a.TargetConfig),
		marshalJSON(a.AttachmentRules), retryJSON, formatTime(a.CreatedAt), formatTime(a.UpdatedAt),
	)
	if isForeignKeyErr(err) {
		return domain.ValidationError("referenced channel or template does not exist", map[string]any{"channel_id": a.ChannelID})
	}
	return err
}

const selectRuleSQL = `
	SELECT id, name, description, enabled, trigger_kind, watch_source_id, path_pattern,
	       cron_expression, timezone, variables_json, priority,
	       auto_pause_enabled, auto_pause_threshold, auto_paused_at, auto_pause_reason,
	       consecutive_failures, total_deliveries, last_run_at, next_run_at, created_at, updated_at
	FROM rules`

func scanRuleRow(row interface{ Scan(dest ...any) error }) (domain.Rule, error) {
	var r domain.Rule
	var en, autoPause int
	var trigger, varsJSON, created, updated string
	var wsID, autoPausedAt, lastRun, nextRun sql.NullString
	err := row.Scan(
		&r.ID, &r.Name, &r.Description, &en, &trigger, &wsID, &r.PathPattern,
		&r.CronExpression, &r.Timezone, &varsJSON, &r.Priority,
		&autoPause, &r.AutoPauseThreshold, &autoPausedAt, &r.AutoPauseReason,
		&r.ConsecutiveFailures, &r.TotalDeliveries, &lastRun, &nextRun, &created, &updated,
	)
	if err != nil {
		return r, err
	}
	r.Enabled = en != 0
	r.AutoPauseEnabled = autoPause != 0
	r.TriggerKind = domain.TriggerKind(trigger)
	if wsID.Valid {
		r.WatchSourceID = &wsID.String
	}
	r.Variables = unmarshalJSON(varsJSON, map[string]any{})
	r.AutoPausedAt = parseTimePtr(autoPausedAt)
	r.LastRunAt = parseTimePtr(lastRun)
	r.NextRunAt = parseTimePtr(nextRun)
	r.CreatedAt = parseTime(created)
	r.UpdatedAt = parseTime(updated)
	return r, nil
}

func (s *Store) loadRuleActions(ctx context.Context, ruleID string) ([]domain.RuleAction, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, rule_id, position, name, enabled, channel_id, fallback_channel_id,
		       template_id, target_config_json, attachment_rules_json, retry_policy_json,
		       created_at, updated_at
		FROM rule_actions WHERE rule_id = ? ORDER BY position ASC
	`, ruleID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.RuleAction, 0)
	for rows.Next() {
		var a domain.RuleAction
		var en int
		var fbID, tplID, retryJSON sql.NullString
		var targetJSON, attachJSON, created, updated string
		if err := rows.Scan(
			&a.ID, &a.RuleID, &a.Position, &a.Name, &en, &a.ChannelID, &fbID,
			&tplID, &targetJSON, &attachJSON, &retryJSON, &created, &updated,
		); err != nil {
			return nil, err
		}
		a.Enabled = en != 0
		if fbID.Valid {
			a.FallbackChannelID = &fbID.String
		}
		if tplID.Valid {
			a.TemplateID = &tplID.String
		}
		a.TargetConfig = unmarshalJSON(targetJSON, map[string]any{})
		a.AttachmentRules = unmarshalJSON(attachJSON, []domain.AttachmentRule{})
		if retryJSON.Valid && retryJSON.String != "" {
			rp := unmarshalJSON(retryJSON.String, domain.RetryPolicy{})
			a.RetryPolicy = &rp
		}
		a.CreatedAt = parseTime(created)
		a.UpdatedAt = parseTime(updated)
		items = append(items, a)
	}
	return items, rows.Err()
}

func (s *Store) GetRule(ctx context.Context, id string) (domain.Rule, error) {
	r, err := scanRuleRow(s.readDB.QueryRowContext(ctx, selectRuleSQL+" WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return r, domain.NotFoundError("rule", id)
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

func (s *Store) ListRules(ctx context.Context, triggerKind string, onlyEnabled bool) ([]domain.Rule, error) {
	q := selectRuleSQL + " WHERE 1=1"
	var args []any
	if triggerKind != "" {
		q += " AND trigger_kind = ?"
		args = append(args, triggerKind)
	}
	if onlyEnabled {
		q += " AND enabled = 1"
	}
	q += " ORDER BY priority DESC, created_at DESC"

	rows, err := s.readDB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.Rule, 0)
	for rows.Next() {
		r, scanErr := scanRuleRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range items {
		actions, loadErr := s.loadRuleActions(ctx, items[i].ID)
		if loadErr != nil {
			return nil, loadErr
		}
		items[i].Actions = actions
	}
	return items, nil
}

func (s *Store) ListEnabledRulesByWatchSource(ctx context.Context, watchSourceID string) ([]domain.Rule, error) {
	rows, err := s.readDB.QueryContext(ctx,
		selectRuleSQL+` WHERE enabled = 1 AND trigger_kind = ? AND watch_source_id = ? ORDER BY priority DESC`,
		string(domain.TriggerFileChange), watchSourceID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.Rule, 0)
	for rows.Next() {
		r, scanErr := scanRuleRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range items {
		actions, loadErr := s.loadRuleActions(ctx, items[i].ID)
		if loadErr != nil {
			return nil, loadErr
		}
		items[i].Actions = actions
	}
	return items, nil
}

// ---------------------------------------------------------------------------
// FileEvents & AuditLogs
// ---------------------------------------------------------------------------

func (s *Store) RecordFileEvent(ctx context.Context, ev domain.FileEvent) (domain.FileEvent, error) {
	if ev.ID == "" {
		ev.ID = domain.NewID("fev")
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = s.clock.Now()
	}
	if ev.MatchedRuleIDs == nil {
		ev.MatchedRuleIDs = []string{}
	}
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO file_events (
			id, watch_source_id, event_type, path, relative_path, size, sha256,
			matched_rule_ids_json, deliveries_created, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		ev.ID, ev.WatchSourceID, ev.EventType, ev.Path, ev.RelativePath, ev.Size, ev.SHA256,
		marshalJSON(ev.MatchedRuleIDs), ev.DeliveriesCreated, formatTime(ev.CreatedAt),
	)
	return ev, err
}

func (s *Store) ListFileEvents(ctx context.Context, onlyUnmatched bool, limit, offset int) ([]domain.FileEvent, int, error) {
	return s.ListFileEventsSearch(ctx, onlyUnmatched, "", limit, offset)
}

func (s *Store) ListFileEventsSearch(ctx context.Context, onlyUnmatched bool, q string, limit, offset int) ([]domain.FileEvent, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where := " WHERE 1=1"
	var args []any
	if onlyUnmatched {
		where += " AND deliveries_created = 0"
	}
	if trimmed := strings.TrimSpace(q); trimmed != "" {
		like := "%" + trimmed + "%"
		where += " AND (relative_path LIKE ? OR path LIKE ? OR event_type LIKE ? OR sha256 LIKE ?)"
		args = append(args, like, like, like, like)
	}
	var total int
	if err := s.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM file_events"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, watch_source_id, event_type, path, relative_path, size, sha256,
		       matched_rule_ids_json, deliveries_created, created_at
		FROM file_events`+where+` ORDER BY created_at DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.FileEvent, 0)
	for rows.Next() {
		var ev domain.FileEvent
		var matchedJSON, created string
		if err := rows.Scan(
			&ev.ID, &ev.WatchSourceID, &ev.EventType, &ev.Path, &ev.RelativePath,
			&ev.Size, &ev.SHA256, &matchedJSON, &ev.DeliveriesCreated, &created,
		); err != nil {
			return nil, 0, err
		}
		ev.MatchedRuleIDs = unmarshalJSON(matchedJSON, []string{})
		ev.CreatedAt = parseTime(created)
		items = append(items, ev)
	}
	return items, total, rows.Err()
}

func (s *Store) RecordAudit(ctx context.Context, actor, action, entityType, entityID string, detail map[string]any) error {
	if via := domain.ClientSource(ctx); via != "" {
		m := make(map[string]any, len(detail)+1)
		for k, v := range detail {
			m[k] = v
		}
		m["via"] = via
		detail = m
	}
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO audit_logs (id, actor, action, entity_type, entity_id, detail_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, domain.NewID("aud"), actor, action, entityType, entityID, marshalJSON(detail), formatTime(s.clock.Now()))
	return err
}

// ListAuditLogs returns paginated audit log entries filtered by optional entityType and search query q.
func (s *Store) ListAuditLogs(ctx context.Context, entityType, q string, limit, offset int) ([]domain.AuditLog, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	where := " WHERE 1=1"
	var args []any
	if trimmed := strings.TrimSpace(entityType); trimmed != "" {
		where += " AND entity_type = ?"
		args = append(args, trimmed)
	}
	if trimmed := strings.TrimSpace(q); trimmed != "" {
		like := "%" + trimmed + "%"
		where += " AND (actor LIKE ? OR action LIKE ? OR entity_type LIKE ? OR entity_id LIKE ? OR detail_json LIKE ?)"
		args = append(args, like, like, like, like, like)
	}
	var total int
	if err := s.readDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_logs"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, actor, action, entity_type, entity_id, detail_json, created_at
		FROM audit_logs`+where+` ORDER BY created_at DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.AuditLog, 0)
	for rows.Next() {
		var entry domain.AuditLog
		var detailJSON, created string
		if err := rows.Scan(&entry.ID, &entry.Actor, &entry.Action, &entry.EntityType, &entry.EntityID, &detailJSON, &created); err != nil {
			return nil, 0, err
		}
		entry.Detail = unmarshalJSON(detailJSON, map[string]any{})
		entry.CreatedAt = parseTime(created)
		items = append(items, entry)
	}
	return items, total, rows.Err()
}

// ---------------------------------------------------------------------------
// Users, Sessions & App Settings
// ---------------------------------------------------------------------------

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var count int
	err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count)
	return count, err
}

func (s *Store) CreateUser(ctx context.Context, u domain.User) (domain.User, error) {
	now := s.clock.Now()
	if u.ID == "" {
		u.ID = domain.NewID("usr")
	}
	u.CreatedAt = now
	u.UpdatedAt = now
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO users (id, username, email, display_name, avatar_url, password_hash, role, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, u.ID, u.Username, u.Email, u.DisplayName, u.AvatarURL, u.PasswordHash, string(u.Role), boolToInt(u.Enabled),
		formatTime(u.CreatedAt), formatTime(u.UpdatedAt))
	if err != nil {
		if isUniqueConstraintErr(err) {
			if strings.Contains(strings.ToLower(err.Error()), "email") {
				return u, domain.ConflictError("email address is already in use", map[string]any{"field": "email", "email": u.Email})
			}
			return u, domain.ConflictError("username already exists", map[string]any{"field": "username", "username": u.Username})
		}
		return u, err
	}
	return u, nil
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (domain.User, error) {
	return s.scanUser(s.readDB.QueryRowContext(ctx, `
		SELECT id, username, email, display_name, avatar_url, password_hash, role, enabled, last_login_at, created_at, updated_at
		FROM users WHERE username = ?
	`, username))
}

func (s *Store) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	return s.scanUser(s.readDB.QueryRowContext(ctx, `
		SELECT id, username, email, display_name, avatar_url, password_hash, role, enabled, last_login_at, created_at, updated_at
		FROM users WHERE id = ?
	`, id))
}

func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, username, email, display_name, avatar_url, password_hash, role, enabled, last_login_at, created_at, updated_at
		FROM users ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]domain.User, 0)
	for rows.Next() {
		u, err := s.scanUser(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, u)
	}
	return items, rows.Err()
}

func (s *Store) scanUser(row interface{ Scan(dest ...any) error }) (domain.User, error) {
	var u domain.User
	var role, created, updated string
	var en int
	var lastLogin sql.NullString
	err := row.Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.AvatarURL, &u.PasswordHash, &role, &en, &lastLogin, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return u, domain.NotFoundError("user", "")
	}
	if err != nil {
		return u, err
	}
	u.Role = domain.UserRole(role)
	u.Enabled = en != 0
	u.LastLoginAt = parseTimePtr(lastLogin)
	u.CreatedAt = parseTime(created)
	u.UpdatedAt = parseTime(updated)
	return u, nil
}

func (s *Store) UpdateUserPassword(ctx context.Context, userID, passwordHash string) error {
	now := formatTime(s.clock.Now())
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, passwordHash, now, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.NotFoundError("user", userID)
	}
	// Revoke all existing sessions on password change.
	_, _ = tx.ExecContext(ctx, `DELETE FROM user_sessions WHERE user_id = ?`, userID)
	return tx.Commit()
}

func (s *Store) CreateSession(ctx context.Context, sess domain.UserSession) (domain.UserSession, error) {
	now := s.clock.Now()
	if sess.ID == "" {
		sess.ID = domain.NewID("ses")
	}
	sess.CreatedAt = now
	sess.LastSeenAt = now
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO user_sessions (id, user_id, token_hash, user_agent, ip_address, expires_at, last_seen_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, sess.ID, sess.UserID, sess.TokenHash, sess.UserAgent, sess.IPAddress,
		formatTime(sess.ExpiresAt), formatTime(sess.LastSeenAt), formatTime(sess.CreatedAt))
	if err == nil {
		_, _ = s.writeDB.ExecContext(ctx, `UPDATE users SET last_login_at = ?, updated_at = ? WHERE id = ?`,
			formatTime(now), formatTime(now), sess.UserID)
	}
	return sess, err
}

func (s *Store) GetSessionByTokenHash(ctx context.Context, tokenHash string) (domain.UserSession, domain.User, error) {
	var sess domain.UserSession
	var u domain.User
	var expires, lastSeen, sCreated, role, uCreated, uUpdated string
	var uEnabled int
	var lastLogin sql.NullString

	err := s.readDB.QueryRowContext(ctx, `
		SELECT s.id, s.user_id, s.token_hash, s.user_agent, s.ip_address, s.expires_at, s.last_seen_at, s.created_at,
		       u.id, u.username, u.email, u.display_name, u.avatar_url, u.password_hash, u.role, u.enabled, u.last_login_at, u.created_at, u.updated_at
		FROM user_sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ?
	`, tokenHash).Scan(
		&sess.ID, &sess.UserID, &sess.TokenHash, &sess.UserAgent, &sess.IPAddress, &expires, &lastSeen, &sCreated,
		&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.AvatarURL, &u.PasswordHash, &role, &uEnabled, &lastLogin, &uCreated, &uUpdated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return sess, u, domain.UnauthorizedError("invalid or expired session")
	}
	if err != nil {
		return sess, u, err
	}
	sess.ExpiresAt = parseTime(expires)
	sess.LastSeenAt = parseTime(lastSeen)
	sess.CreatedAt = parseTime(sCreated)
	u.Role = domain.UserRole(role)
	u.Enabled = uEnabled != 0
	u.LastLoginAt = parseTimePtr(lastLogin)
	u.CreatedAt = parseTime(uCreated)
	u.UpdatedAt = parseTime(uUpdated)
	return sess, u, nil
}

func (s *Store) DeleteSessionByTokenHash(ctx context.Context, tokenHash string) error {
	_, err := s.writeDB.ExecContext(ctx, `DELETE FROM user_sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) GetAppSetting(ctx context.Context, key string) (map[string]any, bool, error) {
	var raw string
	err := s.readDB.QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return unmarshalJSON(raw, map[string]any{}), true, nil
}

func (s *Store) SetAppSetting(ctx context.Context, key string, val map[string]any) error {
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO app_settings (key, value_json, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = excluded.updated_at
	`, key, marshalJSON(val), formatTime(s.clock.Now()))
	return err
}

// PruneOldRecords deletes expired deliveries, file events, sessions, signed downloads, and audit logs.
func (s *Store) PruneOldRecords(ctx context.Context, retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		return 0, nil
	}
	nowStr := formatTime(s.clock.Now())
	cutoff := formatTime(s.clock.Now().Add(-time.Duration(retentionDays) * 24 * time.Hour))
	var total int64
	if res, err := s.writeDB.ExecContext(ctx, `
		DELETE FROM deliveries WHERE status IN (?, ?, ?) AND created_at < ?
	`, string(domain.DeliverySucceeded), string(domain.DeliveryFailed), string(domain.DeliveryCanceled), cutoff); err == nil {
		n, _ := res.RowsAffected()
		total += n
	} else {
		return 0, fmt.Errorf("prune deliveries: %w", err)
	}
	if res, err := s.writeDB.ExecContext(ctx, `DELETE FROM file_events WHERE created_at < ?`, cutoff); err == nil {
		n, _ := res.RowsAffected()
		total += n
	} else {
		return total, fmt.Errorf("prune file_events: %w", err)
	}
	if res, err := s.writeDB.ExecContext(ctx, `DELETE FROM user_sessions WHERE expires_at < ?`, nowStr); err == nil {
		n, _ := res.RowsAffected()
		total += n
	}
	if res, err := s.writeDB.ExecContext(ctx, `DELETE FROM signed_downloads WHERE expires_at < ? OR (expires_at < ? AND COALESCE(json_array_length(bundle_manifest_json),0)=0)`, cutoff, nowStr); err == nil {
		n, _ := res.RowsAffected()
		total += n
	}
	if res, err := s.writeDB.ExecContext(ctx, `DELETE FROM audit_logs WHERE created_at < ?`, cutoff); err == nil {
		n, _ := res.RowsAffected()
		total += n
	} else {
		return total, fmt.Errorf("prune audit_logs: %w", err)
	}
	return total, nil
}
