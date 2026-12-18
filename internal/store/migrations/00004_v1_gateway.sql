-- +goose Up
-- Watchpost v1.0 Gateway: CAS Blob Vault, Signed Downloads, Scoped API Keys,
-- Persistent Watcher Watermarks, Two-Stage Pipeline, and Template Format Config.

CREATE TABLE IF NOT EXISTS cas_blobs (
    sha256        TEXT PRIMARY KEY,
    size          INTEGER NOT NULL,
    rel_path      TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    last_accessed TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_cas_blobs_accessed ON cas_blobs (last_accessed ASC);

CREATE TABLE IF NOT EXISTS delivery_blobs (
    delivery_id    TEXT NOT NULL REFERENCES deliveries(id) ON DELETE CASCADE,
    sha256         TEXT NOT NULL REFERENCES cas_blobs(sha256) ON DELETE CASCADE,
    source_name    TEXT NOT NULL,
    delivered_name TEXT NOT NULL,
    content_type   TEXT NOT NULL DEFAULT 'application/octet-stream',
    size           INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (delivery_id, sha256)
);
CREATE INDEX IF NOT EXISTS ix_delivery_blobs_sha ON delivery_blobs (sha256);

CREATE TABLE IF NOT EXISTS signed_downloads (
    id               TEXT PRIMARY KEY,
    token_hash       TEXT NOT NULL UNIQUE,
    delivery_id      TEXT REFERENCES deliveries(id) ON DELETE CASCADE,
    blob_sha256      TEXT NOT NULL REFERENCES cas_blobs(sha256) ON DELETE CASCADE,
    filename         TEXT NOT NULL,
    content_type     TEXT NOT NULL DEFAULT 'application/octet-stream',
    size             INTEGER NOT NULL DEFAULT 0,
    max_downloads    INTEGER NOT NULL DEFAULT 0,
    download_count   INTEGER NOT NULL DEFAULT 0,
    expires_at       TEXT NOT NULL,
    created_at       TEXT NOT NULL,
    last_download_at TEXT
);
CREATE INDEX IF NOT EXISTS ix_signed_downloads_blob ON signed_downloads (blob_sha256, expires_at);

CREATE TABLE IF NOT EXISTS api_keys (
    id                    TEXT PRIMARY KEY,
    name                  TEXT NOT NULL,
    key_prefix            TEXT NOT NULL,
    token_hash            TEXT NOT NULL UNIQUE,
    role                  TEXT NOT NULL DEFAULT 'operator',
    ingest_only           INTEGER NOT NULL DEFAULT 0,
    allowed_rule_ids_json TEXT NOT NULL DEFAULT '[]',
    expires_at            TEXT,
    last_used_at          TEXT,
    created_by            TEXT NOT NULL DEFAULT '',
    created_at            TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS watch_file_states (
    watch_source_id TEXT NOT NULL REFERENCES watch_sources(id) ON DELETE CASCADE,
    rel_path        TEXT NOT NULL,
    size            INTEGER NOT NULL,
    mtime_unix_ns   INTEGER NOT NULL,
    sha256          TEXT NOT NULL DEFAULT '',
    updated_at      TEXT NOT NULL,
    PRIMARY KEY (watch_source_id, rel_path)
);

ALTER TABLE watch_sources ADD COLUMN last_reconciled_at TEXT;

ALTER TABLE deliveries ADD COLUMN depends_on_id TEXT REFERENCES deliveries(id) ON DELETE SET NULL;
ALTER TABLE deliveries ADD COLUMN stage INTEGER NOT NULL DEFAULT 1;
ALTER TABLE deliveries ADD COLUMN pipeline_group_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS ix_deliveries_depends ON deliveries (status, depends_on_id);

ALTER TABLE content_templates ADD COLUMN format_config_json TEXT NOT NULL DEFAULT '{}';

CREATE UNIQUE INDEX IF NOT EXISTS ux_users_email_nonempty
    ON users (LOWER(email)) WHERE email != '';

-- +goose Down
DROP INDEX IF EXISTS ux_users_email_nonempty;
DROP INDEX IF EXISTS ix_deliveries_depends;
DROP TABLE IF EXISTS watch_file_states;
DROP TABLE IF EXISTS api_keys;
DROP TABLE IF EXISTS signed_downloads;
DROP TABLE IF EXISTS delivery_blobs;
DROP TABLE IF EXISTS cas_blobs;
