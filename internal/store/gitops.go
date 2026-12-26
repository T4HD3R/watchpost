package store

import "context"

func (s *Store) ConfigRevision(ctx context.Context) (int64, error) {
	var n int64
	e := s.readDB.QueryRowContext(ctx, "SELECT revision FROM config_revision WHERE id=1").Scan(&n)
	return n, e
}
