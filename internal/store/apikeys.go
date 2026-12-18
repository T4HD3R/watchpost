package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/T4HD3R/watchpost/internal/domain"
)

// CreateAPIKey inserts a new database-managed scoped API key (token must already be hashed).
func (s *Store) CreateAPIKey(ctx context.Context, k domain.APIKey) (domain.APIKey, error) {
	now := s.clock.Now()
	if k.ID == "" {
		k.ID = domain.NewID("key")
	}
	if !k.Role.Valid() {
		k.Role = domain.RoleOperator
	}
	if k.AllowedRuleIDs == nil {
		k.AllowedRuleIDs = []string{}
	}
	k.CreatedAt = now

	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO api_keys (
			id, name, key_prefix, token_hash, role, ingest_only, allowed_rule_ids_json,
			expires_at, last_used_at, created_by, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?)
	`,
		k.ID, strings.TrimSpace(k.Name), k.KeyPrefix, k.TokenHash, string(k.Role), boolToInt(k.IngestOnly),
		marshalJSON(k.AllowedRuleIDs), formatTimePtr(k.ExpiresAt), k.CreatedBy, formatTime(k.CreatedAt),
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return k, domain.ConflictError("API key token already exists", nil)
		}
		return k, fmt.Errorf("create api key: %w", err)
	}
	return k, nil
}

// GetAPIKeyByTokenHash retrieves an API key by its SHA-256 token hash.
func (s *Store) GetAPIKeyByTokenHash(ctx context.Context, tokenHash string) (domain.APIKey, error) {
	k, err := scanAPIKeyRow(s.readDB.QueryRowContext(ctx, `
		SELECT id, name, key_prefix, token_hash, role, ingest_only, allowed_rule_ids_json,
		       expires_at, last_used_at, created_by, created_at
		FROM api_keys WHERE token_hash = ?
	`, tokenHash))
	if errors.Is(err, sql.ErrNoRows) {
		return k, domain.UnauthorizedError("invalid or expired API key")
	}
	return k, err
}

// GetAPIKey retrieves an API key by ID.
func (s *Store) GetAPIKey(ctx context.Context, id string) (domain.APIKey, error) {
	k, err := scanAPIKeyRow(s.readDB.QueryRowContext(ctx, `
		SELECT id, name, key_prefix, token_hash, role, ingest_only, allowed_rule_ids_json,
		       expires_at, last_used_at, created_by, created_at
		FROM api_keys WHERE id = ?
	`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return k, domain.NotFoundError("api_key", id)
	}
	return k, err
}

// ListAPIKeys returns all database-managed API keys ordered newest first.
func (s *Store) ListAPIKeys(ctx context.Context) ([]domain.APIKey, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, name, key_prefix, token_hash, role, ingest_only, allowed_rule_ids_json,
		       expires_at, last_used_at, created_by, created_at
		FROM api_keys ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.APIKey, 0)
	for rows.Next() {
		k, scanErr := scanAPIKeyRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, k)
	}
	return items, rows.Err()
}

// DeleteAPIKey permanently revokes an API key.
func (s *Store) DeleteAPIKey(ctx context.Context, id string) error {
	res, err := s.writeDB.ExecContext(ctx, `DELETE FROM api_keys WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.NotFoundError("api_key", id)
	}
	return nil
}

// TouchAPIKeyLastUsed updates last_used_at for an API key.
func (s *Store) TouchAPIKeyLastUsed(ctx context.Context, id string) error {
	_, err := s.writeDB.ExecContext(ctx, `UPDATE api_keys SET last_used_at = ? WHERE id = ?`, formatTime(s.clock.Now()), id)
	return err
}

func scanAPIKeyRow(row interface{ Scan(dest ...any) error }) (domain.APIKey, error) {
	var k domain.APIKey
	var role, ruleIDsJSON, created string
	var ingestOnly int
	var expires, lastUsed sql.NullString
	err := row.Scan(
		&k.ID, &k.Name, &k.KeyPrefix, &k.TokenHash, &role, &ingestOnly, &ruleIDsJSON,
		&expires, &lastUsed, &k.CreatedBy, &created,
	)
	if err != nil {
		return k, err
	}
	k.Role = domain.UserRole(role)
	k.IngestOnly = ingestOnly != 0
	k.AllowedRuleIDs = unmarshalJSON(ruleIDsJSON, []string{})
	k.ExpiresAt = parseTimePtr(expires)
	k.LastUsedAt = parseTimePtr(lastUsed)
	k.CreatedAt = parseTime(created)
	return k, nil
}
