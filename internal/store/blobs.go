package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

// ---------------------------------------------------------------------------
// CAS Blobs & Delivery Blobs
// ---------------------------------------------------------------------------

func (s *Store) UpsertCASBlob(ctx context.Context, b domain.CASBlob) error {
	now := s.clock.Now()
	if b.CreatedAt.IsZero() {
		b.CreatedAt = now
	}
	if b.LastAccessed.IsZero() {
		b.LastAccessed = now
	}
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO cas_blobs (sha256, size, rel_path, created_at, last_accessed)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(sha256) DO UPDATE SET last_accessed = excluded.last_accessed
	`, b.SHA256, b.Size, b.RelPath, formatTime(b.CreatedAt), formatTime(b.LastAccessed))
	return err
}

func (s *Store) GetCASBlob(ctx context.Context, sha256Hex string) (domain.CASBlob, error) {
	var b domain.CASBlob
	var created, accessed string
	err := s.readDB.QueryRowContext(ctx, `
		SELECT sha256, size, rel_path, created_at, last_accessed
		FROM cas_blobs WHERE sha256 = ?
	`, sha256Hex).Scan(&b.SHA256, &b.Size, &b.RelPath, &created, &accessed)
	if errors.Is(err, sql.ErrNoRows) {
		return b, domain.NotFoundError("cas_blob", sha256Hex)
	}
	if err != nil {
		return b, err
	}
	b.CreatedAt = parseTime(created)
	b.LastAccessed = parseTime(accessed)
	return b, nil
}

func (s *Store) TouchCASBlob(ctx context.Context, sha256Hex string) error {
	_, err := s.writeDB.ExecContext(ctx, `
		UPDATE cas_blobs SET last_accessed = ? WHERE sha256 = ?
	`, formatTime(s.clock.Now()), sha256Hex)
	return err
}

func (s *Store) DeleteCASBlob(ctx context.Context, sha256Hex string) error {
	_, err := s.writeDB.ExecContext(ctx, `DELETE FROM cas_blobs WHERE sha256 = ?`, sha256Hex)
	return err
}

func (s *Store) ListAllCASBlobHashes(ctx context.Context) (map[string]struct{}, error) {
	rows, err := s.readDB.QueryContext(ctx, `SELECT sha256 FROM cas_blobs`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]struct{})
	for rows.Next() {
		var h string
		if scanErr := rows.Scan(&h); scanErr != nil {
			return nil, scanErr
		}
		out[h] = struct{}{}
	}
	return out, rows.Err()
}

// GetStorageStats computes total and declaratively-pinned CAS blob usage.
func (s *Store) GetStorageStats(ctx context.Context, maxBlobDiskBytes int64) (domain.StorageStats, error) {
	var st domain.StorageStats
	st.MaxBlobDiskBytes = maxBlobDiskBytes
	if err := s.readDB.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(size), 0) FROM cas_blobs
	`).Scan(&st.BlobCount, &st.TotalDiskBytes); err != nil {
		return st, err
	}
	if err := s.readDB.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(cb.size), 0)
		FROM cas_blobs cb
		WHERE EXISTS (
			SELECT 1
			FROM delivery_blobs db
			JOIN deliveries d ON d.id = db.delivery_id
			WHERE db.sha256 = cb.sha256
			  AND d.status IN ('staged', 'pending', 'running')
		)
	`).Scan(&st.PinnedBlobCount, &st.PinnedDiskBytes); err != nil {
		return st, err
	}
	nowStr := formatTime(s.clock.Now())
	_ = s.readDB.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM signed_downloads
		WHERE revoked_at IS NULL AND expires_at > ? AND (max_downloads = 0 OR download_count < max_downloads)
	`, nowStr).Scan(&st.SignedDownloadCount)
	return st, nil
}

// ListEvictableExpiredBlobs returns unpinned blobs older than cutoff that have no active signed_downloads.
func (s *Store) ListEvictableExpiredBlobs(ctx context.Context, cutoff time.Time) ([]domain.CASBlob, error) {
	nowStr := formatTime(s.clock.Now())
	cutoffStr := formatTime(cutoff)
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT cb.sha256, cb.size, cb.rel_path, cb.created_at, cb.last_accessed
		FROM cas_blobs cb
		WHERE cb.created_at < ?
		  AND NOT EXISTS (
			SELECT 1
			FROM delivery_blobs db
			JOIN deliveries d ON d.id = db.delivery_id
			WHERE db.sha256 = cb.sha256
			  AND d.status IN ('staged', 'pending', 'running')
		  )
		  AND NOT EXISTS (
			SELECT 1
			FROM signed_downloads sd
			WHERE (sd.blob_sha256 = cb.sha256 OR EXISTS (SELECT 1 FROM json_each(sd.bundle_manifest_json) j WHERE json_extract(j.value,'$.sha256') = cb.sha256)) AND sd.revoked_at IS NULL
			  AND sd.expires_at >= ?
		  )
		ORDER BY cb.last_accessed ASC
	`, cutoffStr, nowStr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanCASBlobRows(rows)
}

// ListEvictableBlobsForQuota returns all unpinned blobs older than the 5-minute in-flight upload grace window,
// ordered by eviction priority: blobs without active signed_downloads first, then oldest last_accessed.
func (s *Store) ListEvictableBlobsForQuota(ctx context.Context) ([]domain.CASBlob, error) {
	now := s.clock.Now()
	nowStr := formatTime(now)
	graceCutoff := formatTime(now.Add(-5 * time.Minute))
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT cb.sha256, cb.size, cb.rel_path, cb.created_at, cb.last_accessed
		FROM cas_blobs cb
		WHERE cb.created_at < ?
		  AND NOT EXISTS (
			SELECT 1
			FROM delivery_blobs db
			JOIN deliveries d ON d.id = db.delivery_id
			WHERE db.sha256 = cb.sha256
			  AND d.status IN ('staged', 'pending', 'running')
		)
		ORDER BY
			CASE WHEN EXISTS (
				SELECT 1 FROM signed_downloads sd
				WHERE (sd.blob_sha256 = cb.sha256 OR EXISTS (SELECT 1 FROM json_each(sd.bundle_manifest_json) j WHERE json_extract(j.value,'$.sha256') = cb.sha256)) AND sd.revoked_at IS NULL AND sd.expires_at >= ?
			) THEN 1 ELSE 0 END ASC,
			cb.last_accessed ASC
	`, graceCutoff, nowStr)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanCASBlobRows(rows)
}

func scanCASBlobRows(rows *sql.Rows) ([]domain.CASBlob, error) {
	items := make([]domain.CASBlob, 0)
	for rows.Next() {
		var b domain.CASBlob
		var created, accessed string
		if err := rows.Scan(&b.SHA256, &b.Size, &b.RelPath, &created, &accessed); err != nil {
			return nil, err
		}
		b.CreatedAt = parseTime(created)
		b.LastAccessed = parseTime(accessed)
		items = append(items, b)
	}
	return items, rows.Err()
}

// LinkDeliveryBlobs associates one or more CAS blobs with a delivery for declarative pinning.
func (s *Store) LinkDeliveryBlobs(ctx context.Context, deliveryID string, blobs []domain.DeliveryBlob) error {
	if len(blobs) == 0 {
		return nil
	}
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, b := range blobs {
		ct := b.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO delivery_blobs (delivery_id, sha256, source_name, delivered_name, content_type, size)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(delivery_id, sha256) DO UPDATE SET
				source_name = excluded.source_name,
				delivered_name = excluded.delivered_name,
				content_type = excluded.content_type,
				size = excluded.size
		`, deliveryID, b.SHA256, b.SourceName, b.DeliveredName, ct, b.Size); err != nil {
			return fmt.Errorf("link delivery blob %s: %w", b.SHA256, err)
		}
	}
	return tx.Commit()
}

func (s *Store) ListDeliveryBlobs(ctx context.Context, deliveryID string) ([]domain.DeliveryBlob, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT delivery_id, sha256, source_name, delivered_name, content_type, size
		FROM delivery_blobs WHERE delivery_id = ?
	`, deliveryID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.DeliveryBlob, 0)
	for rows.Next() {
		var b domain.DeliveryBlob
		if err := rows.Scan(&b.DeliveryID, &b.SHA256, &b.SourceName, &b.DeliveredName, &b.ContentType, &b.Size); err != nil {
			return nil, err
		}
		items = append(items, b)
	}
	return items, rows.Err()
}

// ---------------------------------------------------------------------------
// Signed Downloads
// ---------------------------------------------------------------------------

func (s *Store) CreateSignedDownload(ctx context.Context, sd domain.SignedDownload) (domain.SignedDownload, error) {
	now := s.clock.Now()
	if sd.ID == "" {
		sd.ID = domain.NewID("dln")
	}
	if sd.ContentType == "" {
		sd.ContentType = "application/octet-stream"
	}
	sd.CreatedAt = now
	manifest, e := json.Marshal(sd.Files)
	if e != nil {
		return sd, e
	}
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO signed_downloads (
			id, token_hash, delivery_id, blob_sha256, filename, content_type,
			size, max_downloads, download_count, expires_at, created_at, last_download_at,label,password_hash,created_by,notify_on_first_download,bundle_manifest_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, NULL,?,?,?,?,?)
	`,
		sd.ID, sd.TokenHash, sd.DeliveryID, sd.BlobSHA256, sd.Filename, sd.ContentType,
		sd.Size, sd.MaxDownloads, formatTime(sd.ExpiresAt), formatTime(sd.CreatedAt), sd.Label, sd.PasswordHash, sd.CreatedBy, sd.NotifyFirst, string(manifest),
	)
	if err != nil {
		return sd, fmt.Errorf("create signed download: %w", err)
	}
	return sd, nil
}

func (s *Store) GetSignedDownloadByTokenHash(ctx context.Context, tokenHash string) (domain.SignedDownload, error) {
	return scanShare(s.readDB.QueryRowContext(ctx, "SELECT "+shareColumns+" FROM signed_downloads WHERE token_hash=?", tokenHash))
}

const shareColumns = "id,token_hash,delivery_id,blob_sha256,filename,content_type,size,max_downloads,download_count,expires_at,created_at,last_download_at,label,password_hash,created_by,revoked_at,notify_on_first_download,bundle_manifest_json"

func scanShare(row interface{ Scan(...any) error }) (domain.SignedDownload, error) {
	var sd domain.SignedDownload
	var deliveryID, lastDownload, revoked sql.NullString
	var expires, created, manifest string
	err := row.Scan(&sd.ID, &sd.TokenHash, &deliveryID, &sd.BlobSHA256, &sd.Filename, &sd.ContentType, &sd.Size, &sd.MaxDownloads, &sd.DownloadCount, &expires, &created, &lastDownload, &sd.Label, &sd.PasswordHash, &sd.CreatedBy, &revoked, &sd.NotifyFirst, &manifest)
	if errors.Is(err, sql.ErrNoRows) {
		return sd, domain.NotFoundError("signed_download", "")
	}
	if err != nil {
		return sd, err
	}
	if deliveryID.Valid {
		sd.DeliveryID = &deliveryID.String
	}
	sd.ExpiresAt = parseTime(expires)
	sd.CreatedAt = parseTime(created)
	sd.LastDownloadAt = parseTimePtr(lastDownload)
	sd.RevokedAt = parseTimePtr(revoked)
	sd.Protected = sd.PasswordHash != ""
	if err := json.Unmarshal([]byte(manifest), &sd.Files); err != nil {
		return sd, err
	}
	return sd, nil
}

// RecordSignedDownloadHit atomically increments download_count if unexpired and within max_downloads,
// and refreshes cas_blobs.last_accessed.
func (s *Store) RecordSignedDownloadHit(ctx context.Context, id, blobSHA256 string) (bool, error) {
	nowStr := formatTime(s.clock.Now())
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
		UPDATE signed_downloads
		SET download_count = download_count + 1, last_download_at = ?
		WHERE id = ? AND revoked_at IS NULL AND expires_at > ? AND (max_downloads = 0 OR download_count < max_downloads)
	`, nowStr, id, nowStr)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return false, nil
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_logs(id,actor,action,entity_type,entity_id,detail_json,created_at)
 SELECT ?, 'recipient','share.first_download','signed_download',id,'{}',? FROM signed_downloads WHERE id=? AND notify_on_first_download=1 AND download_count=1`, domain.NewID("aud"), nowStr, id)
	if err != nil {
		return false, err
	}
	if blobSHA256 != "" {
		_, _ = tx.ExecContext(ctx, `UPDATE cas_blobs SET last_accessed = ? WHERE sha256 = ?`, nowStr, blobSHA256)
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// ---------------------------------------------------------------------------
// Persistent Watcher File States & Watermarks
// ---------------------------------------------------------------------------

func (s *Store) ListWatchFileStates(ctx context.Context, watchSourceID string) (map[string]domain.WatchFileState, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT watch_source_id, rel_path, size, mtime_unix_ns, sha256, updated_at
		FROM watch_file_states
		WHERE watch_source_id = ?
	`, watchSourceID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]domain.WatchFileState)
	for rows.Next() {
		var st domain.WatchFileState
		var updated string
		if err := rows.Scan(&st.WatchSourceID, &st.RelPath, &st.Size, &st.MtimeUnixNS, &st.SHA256, &updated); err != nil {
			return nil, err
		}
		st.UpdatedAt = parseTime(updated)
		out[st.RelPath] = st
	}
	return out, rows.Err()
}

func (s *Store) UpsertWatchFileState(ctx context.Context, st domain.WatchFileState) error {
	return s.UpsertWatchFileStatesBatch(ctx, []domain.WatchFileState{st})
}

func (s *Store) UpsertWatchFileStatesBatch(ctx context.Context, states []domain.WatchFileState) error {
	if len(states) == 0 {
		return nil
	}
	nowStr := formatTime(s.clock.Now())
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO watch_file_states (watch_source_id, rel_path, size, mtime_unix_ns, sha256, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(watch_source_id, rel_path) DO UPDATE SET
			size = excluded.size,
			mtime_unix_ns = excluded.mtime_unix_ns,
			sha256 = CASE WHEN excluded.sha256 != '' THEN excluded.sha256 ELSE watch_file_states.sha256 END,
			updated_at = excluded.updated_at
	`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()

	for _, st := range states {
		ts := nowStr
		if !st.UpdatedAt.IsZero() {
			ts = formatTime(st.UpdatedAt)
		}
		if _, err := stmt.ExecContext(ctx, st.WatchSourceID, st.RelPath, st.Size, st.MtimeUnixNS, st.SHA256, ts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteWatchFileStates(ctx context.Context, watchSourceID string, relPaths []string) error {
	if len(relPaths) == 0 {
		return nil
	}
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `DELETE FROM watch_file_states WHERE watch_source_id = ? AND rel_path = ?`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()

	for _, rel := range relPaths {
		if _, err := stmt.ExecContext(ctx, watchSourceID, rel); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UpdateWatchSourceLastReconciled(ctx context.Context, watchSourceID string, t time.Time) error {
	_, err := s.writeDB.ExecContext(ctx, `
		UPDATE watch_sources SET last_reconciled_at = ? WHERE id = ?
	`, formatTime(t), watchSourceID)
	return err
}
