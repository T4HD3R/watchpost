package store

import (
	"context"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

func (s *Store) ListShares(ctx context.Context, status, delivery, search string, offset, limit int) ([]domain.SignedDownload, error) {
	const state = "CASE WHEN revoked_at IS NOT NULL THEN 'revoked' WHEN expires_at<=? THEN 'expired' WHEN max_downloads>0 AND download_count>=max_downloads THEN 'exhausted' ELSE 'active' END"
	rows, err := s.readDB.QueryContext(ctx, "SELECT "+shareColumns+" FROM signed_downloads WHERE (?='' OR "+state+"=?) AND (?='' OR delivery_id=?) AND (?='' OR instr(lower(filename||' '||label),lower(?))>0) ORDER BY created_at DESC,id LIMIT ? OFFSET ?", status, formatTime(s.clock.Now()), status, delivery, delivery, search, search, limit, offset)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.SignedDownload{}
	for rows.Next() {
		v, e := scanShare(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) RevokeShare(ctx context.Context, id string) error {
	res, e := s.writeDB.ExecContext(ctx, "UPDATE signed_downloads SET revoked_at=COALESCE(revoked_at,?) WHERE id=?", formatTime(s.clock.Now()), id)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e == nil && n == 0 {
		return domain.NotFoundError("share", id)
	}
	return e
}
func (s *Store) ExtendShare(ctx context.Context, id string, expiry time.Time, limit *int) error {
	res, e := s.writeDB.ExecContext(ctx, "UPDATE signed_downloads SET expires_at=MAX(expires_at,?),max_downloads=COALESCE(?,max_downloads) WHERE id=? AND revoked_at IS NULL", formatTime(expiry), limit, id)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e == nil && n == 0 {
		return domain.ConflictError("share missing or revoked", nil)
	}
	return e
}
