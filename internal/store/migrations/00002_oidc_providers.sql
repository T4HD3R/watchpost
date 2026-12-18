-- +goose Up
-- OIDC/OAuth2 login providers and user identity links

CREATE TABLE IF NOT EXISTS oidc_providers (
    id                     TEXT PRIMARY KEY,
    slug                   TEXT NOT NULL UNIQUE,
    name                   TEXT NOT NULL,
    issuer_url             TEXT NOT NULL,
    client_id              TEXT NOT NULL,
    client_secret_enc      TEXT NOT NULL DEFAULT '',
    scopes                 TEXT NOT NULL DEFAULT 'openid profile email',
    authorization_endpoint TEXT NOT NULL DEFAULT '',
    token_endpoint         TEXT NOT NULL DEFAULT '',
    userinfo_endpoint      TEXT NOT NULL DEFAULT '',
    jwks_uri               TEXT NOT NULL DEFAULT '',
    username_claim         TEXT NOT NULL DEFAULT 'preferred_username',
    email_claim            TEXT NOT NULL DEFAULT 'email',
    name_claim             TEXT NOT NULL DEFAULT 'name',
    default_role           TEXT NOT NULL DEFAULT 'viewer',
    auto_create_users      INTEGER NOT NULL DEFAULT 1,
    allowed_domains_json   TEXT NOT NULL DEFAULT '[]',
    enabled                INTEGER NOT NULL DEFAULT 1,
    created_at             TEXT NOT NULL,
    updated_at             TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_oidc_identities (
    id          TEXT PRIMARY KEY,
    user_id     TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider_id TEXT NOT NULL REFERENCES oidc_providers(id) ON DELETE CASCADE,
    subject     TEXT NOT NULL,
    email       TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    UNIQUE (provider_id, subject)
);
CREATE INDEX IF NOT EXISTS ix_user_oidc_user ON user_oidc_identities (user_id);

-- +goose Down
DROP TABLE IF EXISTS user_oidc_identities;
DROP TABLE IF EXISTS oidc_providers;
