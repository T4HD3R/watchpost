-- +goose Up
-- Watchpost v1.0 initial unified schema

CREATE TABLE IF NOT EXISTS watch_sources (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL UNIQUE,
    path            TEXT NOT NULL,
    recursive       INTEGER NOT NULL DEFAULT 1,
    include_globs   TEXT NOT NULL DEFAULT '["*"]',
    exclude_globs   TEXT NOT NULL DEFAULT '[]',
    events          TEXT NOT NULL DEFAULT '["created","modified"]',
    ignore_hidden   INTEGER NOT NULL DEFAULT 1,
    settle_seconds  INTEGER NOT NULL DEFAULT 5,
    enabled         INTEGER NOT NULL DEFAULT 1,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS channels (
    id                   TEXT PRIMARY KEY,
    name                 TEXT NOT NULL UNIQUE,
    category             TEXT NOT NULL,
    driver               TEXT NOT NULL,
    enabled              INTEGER NOT NULL DEFAULT 1,
    is_default           INTEGER NOT NULL DEFAULT 0,
    config_json          TEXT NOT NULL DEFAULT '{}',
    rate_limit_per_min   INTEGER NOT NULL DEFAULT 0,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    last_success_at      TEXT,
    last_failure_at      TEXT,
    last_error_code      TEXT NOT NULL DEFAULT '',
    last_error_message   TEXT NOT NULL DEFAULT '',
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_channels_category ON channels (category, enabled);

CREATE TABLE IF NOT EXISTS content_templates (
    id           TEXT PRIMARY KEY,
    key          TEXT NOT NULL UNIQUE,
    name         TEXT NOT NULL,
    category     TEXT NOT NULL,
    mode         TEXT NOT NULL,
    theme        TEXT NOT NULL DEFAULT 'clean',
    subject_tpl  TEXT NOT NULL DEFAULT '',
    blocks_json  TEXT NOT NULL DEFAULT '[]',
    markdown_tpl TEXT NOT NULL DEFAULT '',
    html_tpl     TEXT NOT NULL DEFAULT '',
    text_tpl     TEXT NOT NULL DEFAULT '',
    json_tpl     TEXT NOT NULL DEFAULT '',
    is_builtin   INTEGER NOT NULL DEFAULT 0,
    enabled      INTEGER NOT NULL DEFAULT 1,
    version      INTEGER NOT NULL DEFAULT 1,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS template_revisions (
    id            TEXT PRIMARY KEY,
    template_id   TEXT NOT NULL REFERENCES content_templates(id) ON DELETE CASCADE,
    version       INTEGER NOT NULL,
    snapshot_json TEXT NOT NULL,
    created_by    TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_template_revisions_tpl ON template_revisions (template_id, version DESC);

CREATE TABLE IF NOT EXISTS rules (
    id                   TEXT PRIMARY KEY,
    name                 TEXT NOT NULL UNIQUE,
    description          TEXT NOT NULL DEFAULT '',
    enabled              INTEGER NOT NULL DEFAULT 0,
    trigger_kind         TEXT NOT NULL,
    watch_source_id      TEXT REFERENCES watch_sources(id) ON DELETE SET NULL,
    path_pattern         TEXT NOT NULL DEFAULT '',
    cron_expression      TEXT NOT NULL DEFAULT '',
    timezone             TEXT NOT NULL DEFAULT 'UTC',
    variables_json       TEXT NOT NULL DEFAULT '{}',
    priority             INTEGER NOT NULL DEFAULT 0,
    auto_pause_enabled   INTEGER NOT NULL DEFAULT 0,
    auto_pause_threshold INTEGER NOT NULL DEFAULT 3,
    auto_paused_at       TEXT,
    auto_pause_reason    TEXT NOT NULL DEFAULT '',
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    total_deliveries     INTEGER NOT NULL DEFAULT 0,
    last_run_at          TEXT,
    next_run_at          TEXT,
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_rules_trigger ON rules (enabled, trigger_kind);
CREATE INDEX IF NOT EXISTS ix_rules_next_run ON rules (enabled, trigger_kind, next_run_at);

CREATE TABLE IF NOT EXISTS rule_actions (
    id                    TEXT PRIMARY KEY,
    rule_id               TEXT NOT NULL REFERENCES rules(id) ON DELETE CASCADE,
    position              INTEGER NOT NULL DEFAULT 0,
    name                  TEXT NOT NULL DEFAULT '',
    enabled               INTEGER NOT NULL DEFAULT 1,
    channel_id            TEXT NOT NULL REFERENCES channels(id) ON DELETE RESTRICT,
    fallback_channel_id   TEXT REFERENCES channels(id) ON DELETE SET NULL,
    template_id           TEXT REFERENCES content_templates(id) ON DELETE SET NULL,
    target_config_json    TEXT NOT NULL DEFAULT '{}',
    attachment_rules_json TEXT NOT NULL DEFAULT '[]',
    retry_policy_json     TEXT,
    created_at            TEXT NOT NULL,
    updated_at            TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_rule_actions_rule ON rule_actions (rule_id, position ASC);

CREATE TABLE IF NOT EXISTS deliveries (
    id                TEXT PRIMARY KEY,
    rule_id           TEXT REFERENCES rules(id) ON DELETE SET NULL,
    action_id         TEXT REFERENCES rule_actions(id) ON DELETE SET NULL,
    channel_id        TEXT REFERENCES channels(id) ON DELETE SET NULL,
    channel_category  TEXT NOT NULL,
    channel_driver    TEXT NOT NULL,
    channel_name      TEXT NOT NULL,
    trigger_kind      TEXT NOT NULL,
    idempotency_key   TEXT NOT NULL UNIQUE,
    status            TEXT NOT NULL,
    priority          INTEGER NOT NULL DEFAULT 0,
    dry_run           INTEGER NOT NULL DEFAULT 0,
    plan_json         TEXT NOT NULL,
    attempt_count     INTEGER NOT NULL DEFAULT 0,
    max_attempts      INTEGER NOT NULL DEFAULT 5,
    next_attempt_at   TEXT NOT NULL,
    lease_owner       TEXT NOT NULL DEFAULT '',
    lease_expires_at  TEXT,
    heartbeat_at      TEXT,
    rendered_subject  TEXT NOT NULL DEFAULT '',
    rendered_body     TEXT NOT NULL DEFAULT '',
    attachments_json  TEXT NOT NULL DEFAULT '[]',
    last_error_code   TEXT NOT NULL DEFAULT '',
    last_error_msg    TEXT NOT NULL DEFAULT '',
    external_id       TEXT NOT NULL DEFAULT '',
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL,
    completed_at      TEXT
);
CREATE INDEX IF NOT EXISTS ix_deliveries_claim ON deliveries (status, next_attempt_at, priority DESC, created_at ASC);
CREATE INDEX IF NOT EXISTS ix_deliveries_lease ON deliveries (status, lease_expires_at);
CREATE INDEX IF NOT EXISTS ix_deliveries_rule ON deliveries (rule_id, created_at DESC);
CREATE INDEX IF NOT EXISTS ix_deliveries_created ON deliveries (created_at DESC);

CREATE TABLE IF NOT EXISTS delivery_attempts (
    id                    TEXT PRIMARY KEY,
    delivery_id           TEXT NOT NULL REFERENCES deliveries(id) ON DELETE CASCADE,
    attempt_number        INTEGER NOT NULL,
    channel_id            TEXT NOT NULL DEFAULT '',
    channel_name          TEXT NOT NULL DEFAULT '',
    channel_driver        TEXT NOT NULL DEFAULT '',
    status                TEXT NOT NULL,
    retryable             INTEGER NOT NULL DEFAULT 0,
    duration_ms           INTEGER NOT NULL DEFAULT 0,
    error_code            TEXT NOT NULL DEFAULT '',
    error_message         TEXT NOT NULL DEFAULT '',
    request_preview       TEXT NOT NULL DEFAULT '',
    response_summary_json TEXT NOT NULL DEFAULT '{}',
    started_at            TEXT NOT NULL,
    finished_at           TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_attempts_delivery ON delivery_attempts (delivery_id, attempt_number ASC);

CREATE TABLE IF NOT EXISTS file_events (
    id                    TEXT PRIMARY KEY,
    watch_source_id       TEXT NOT NULL REFERENCES watch_sources(id) ON DELETE CASCADE,
    event_type            TEXT NOT NULL,
    path                  TEXT NOT NULL,
    relative_path         TEXT NOT NULL,
    size                  INTEGER NOT NULL DEFAULT 0,
    sha256                TEXT NOT NULL DEFAULT '',
    matched_rule_ids_json TEXT NOT NULL DEFAULT '[]',
    deliveries_created    INTEGER NOT NULL DEFAULT 0,
    created_at            TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_file_events_created ON file_events (created_at DESC);

CREATE TABLE IF NOT EXISTS audit_logs (
    id          TEXT PRIMARY KEY,
    actor       TEXT NOT NULL,
    action      TEXT NOT NULL,
    entity_type TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    detail_json TEXT NOT NULL DEFAULT '{}',
    created_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_audit_logs_created ON audit_logs (created_at DESC);

CREATE TABLE IF NOT EXISTS users (
    id            TEXT PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE,
    email         TEXT NOT NULL DEFAULT '',
    display_name  TEXT NOT NULL DEFAULT '',
    password_hash TEXT NOT NULL DEFAULT '',
    role          TEXT NOT NULL DEFAULT 'viewer',
    enabled       INTEGER NOT NULL DEFAULT 1,
    last_login_at TEXT,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_sessions (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash   TEXT NOT NULL UNIQUE,
    user_agent   TEXT NOT NULL DEFAULT '',
    ip_address   TEXT NOT NULL DEFAULT '',
    expires_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    created_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ix_user_sessions_user ON user_sessions (user_id);

CREATE TABLE IF NOT EXISTS app_settings (
    key        TEXT PRIMARY KEY,
    value_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS app_settings;
DROP TABLE IF EXISTS user_sessions;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS file_events;
DROP TABLE IF EXISTS delivery_attempts;
DROP TABLE IF EXISTS deliveries;
DROP TABLE IF EXISTS rule_actions;
DROP TABLE IF EXISTS rules;
DROP TABLE IF EXISTS template_revisions;
DROP TABLE IF EXISTS content_templates;
DROP TABLE IF EXISTS channels;
DROP TABLE IF EXISTS watch_sources;
