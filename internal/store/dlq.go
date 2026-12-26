package store

import (
	"context"

	"github.com/T4HD3R/watchpost/internal/domain"
)

func (s *Store) DQLCandidates(ctx context.Context, mode, status, rule, channel, code string, ids []string) ([]string, error) {
	eligible := "status IN ('failed','canceled')"
	if mode == "cancel" {
		eligible = "status IN ('pending','staged')"
	}
	q := "SELECT id FROM deliveries WHERE " + eligible
	var args []any
	for i, k := range []string{"status", "rule_id", "channel_id", "last_error_code"} {
		v := []string{status, rule, channel, code}[i]
		if v != "" {
			q += " AND " + k + "=?" //nolint:gosec // Column comes from a fixed internal list; values are bound.
			args = append(args, v)
		}
	}
	if len(ids) > 0 {
		q += " AND id IN ("
		for i, v := range ids {
			if i > 0 {
				q += ","
			}
			q += "?"
			args = append(args, v)
		}
		q += ")"
	}
	q += " ORDER BY created_at DESC,id LIMIT 101"
	rows, e := s.readDB.QueryContext(ctx, q, args...)
	if e != nil {
		return nil, e
	}
	defer func() { _ = rows.Close() }()
	var result []string
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		result = append(result, id)
	}
	return result, rows.Err()
}
func (s *Store) ResumeRule(ctx context.Context, id string) error {
	r, e := s.writeDB.ExecContext(ctx, "UPDATE rules SET enabled=1,auto_paused_at=NULL,auto_pause_reason='',consecutive_failures=0,updated_at=? WHERE id=? AND auto_paused_at IS NOT NULL", formatTime(s.clock.Now()), id)
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if n != 1 {
		return domain.ConflictError("rule is not auto-paused", nil)
	}
	return e
}

func (s *Store) SetRuleEnabled(ctx context.Context, id string, enabled bool) error {
	r, e := s.writeDB.ExecContext(ctx, "UPDATE rules SET enabled=?,updated_at=? WHERE id=? AND (?=0 OR auto_paused_at IS NULL)", boolToInt(enabled), formatTime(s.clock.Now()), id, boolToInt(enabled))
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if n != 1 {
		return domain.ConflictError("rule not found or paused", nil)
	}
	return e
}
