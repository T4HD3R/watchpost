package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

type UploadSession struct {
	ID, Owner, RuleID, Name, SHA, Secret, Result string
	Size, Offset                                 int64
	Expiry                                       time.Time
}

func (s *Store) ReserveUpload(ctx context.Context, u UploadSession, budget int64) error {
	tx, e := s.writeDB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer func() { _ = tx.Rollback() }()
	var reserved, count int64
	if e = tx.QueryRowContext(ctx, "SELECT COALESCE(sum(size),0),count(*) FROM upload_sessions WHERE expires_at>? AND result=''", formatTime(s.clock.Now())).Scan(&reserved, &count); e != nil {
		return e
	}
	if u.Size > budget-reserved || count >= 256 {
		return domain.ConflictError("staging capacity reached; complete an upload or wait for expiration", nil)
	}
	_, e = tx.ExecContext(ctx, "INSERT INTO upload_sessions(id,owner,rule_id,filename,size,sha256,secret,expires_at) VALUES(?,?,?,?,?,?,?,?)", u.ID, u.Owner, u.RuleID, u.Name, u.Size, u.SHA, u.Secret, formatTime(u.Expiry))
	if e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) Upload(ctx context.Context, id, owner string) (UploadSession, error) {
	var u UploadSession
	var exp string
	e := s.readDB.QueryRowContext(ctx, "SELECT id,owner,rule_id,filename,size,sha256,offset,secret,result,expires_at FROM upload_sessions WHERE id=? AND owner=? AND expires_at>?", id, owner, formatTime(s.clock.Now())).Scan(&u.ID, &u.Owner, &u.RuleID, &u.Name, &u.Size, &u.SHA, &u.Offset, &u.Secret, &u.Result, &exp)
	if errors.Is(e, sql.ErrNoRows) {
		return u, domain.NotFoundError("upload", id)
	}
	u.Expiry = parseTime(exp)
	return u, e
}
func (s *Store) AdvanceUpload(ctx context.Context, id string, from, to int64, result string) error {
	r, e := s.writeDB.ExecContext(ctx, "UPDATE upload_sessions SET offset=?,result=?,expires_at=? WHERE id=? AND offset=? AND result='' AND expires_at>?", to, result, formatTime(s.clock.Now().Add(24*time.Hour)), id, from, formatTime(s.clock.Now()))
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if e == nil && n != 1 {
		return domain.ConflictError("upload offset or state changed; query HEAD before retrying", nil)
	}
	return e
}
func (s *Store) PruneUploadSessions(ctx context.Context) ([]string, error) {
	rows, e := s.writeDB.QueryContext(ctx, "DELETE FROM upload_sessions WHERE expires_at<=? RETURNING id", formatTime(s.clock.Now()))
	if e != nil {
		return nil, e
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) UploadIndexed(ctx context.Context, id string) (bool, error) {
	var yes bool
	err := s.readDB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM upload_sessions WHERE id=?)", id).Scan(&yes)
	return yes, err
}
