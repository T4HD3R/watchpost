-- +goose Up
CREATE TABLE upload_sessions(
 id TEXT PRIMARY KEY, owner TEXT NOT NULL, rule_id TEXT NOT NULL DEFAULT '',
 filename TEXT NOT NULL, size INTEGER NOT NULL CHECK(size>=0), sha256 TEXT NOT NULL DEFAULT '',
 offset INTEGER NOT NULL DEFAULT 0 CHECK(offset>=0 AND offset<=size),
 secret TEXT NOT NULL DEFAULT '', result TEXT NOT NULL DEFAULT '', expires_at TEXT NOT NULL
);
CREATE INDEX ix_upload_expiry ON upload_sessions(expires_at);
-- +goose Down
DROP TABLE upload_sessions;
