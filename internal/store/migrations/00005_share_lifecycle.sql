-- +goose Up
ALTER TABLE signed_downloads ADD COLUMN label TEXT NOT NULL DEFAULT '';
ALTER TABLE signed_downloads ADD COLUMN password_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE signed_downloads ADD COLUMN revoked_at TEXT;
ALTER TABLE signed_downloads ADD COLUMN created_by TEXT NOT NULL DEFAULT '';
ALTER TABLE signed_downloads ADD COLUMN notify_on_first_download INTEGER NOT NULL DEFAULT 0;
ALTER TABLE signed_downloads ADD COLUMN bundle_manifest_json TEXT NOT NULL DEFAULT '[]';
CREATE INDEX ix_share_listing ON signed_downloads(created_at DESC, id);
-- +goose Down
DROP INDEX ix_share_listing;
ALTER TABLE signed_downloads DROP COLUMN bundle_manifest_json;
ALTER TABLE signed_downloads DROP COLUMN notify_on_first_download;
ALTER TABLE signed_downloads DROP COLUMN created_by;
ALTER TABLE signed_downloads DROP COLUMN revoked_at;
ALTER TABLE signed_downloads DROP COLUMN password_hash;
ALTER TABLE signed_downloads DROP COLUMN label;
