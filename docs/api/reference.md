---
description: "Complete Watchpost REST API endpoint reference covering all 56 OpenAPI 3.1 paths (73 operations) plus raw streaming ingest, signed download, health probe, and Prometheus metrics routes."
---

# API Endpoint Reference

Watchpost's JSON REST API is defined in code with **Huma v2** and compiled directly into an **OpenAPI 3.1.0** contract containing **56 paths / 73 operations**, complemented by dedicated raw streaming, download, probe, and metrics endpoints.

::: tip Interactive & Machine-Readable Schemas
- **Download OpenAPI 3.1 JSON**: <a href="../openapi.json" target="_blank" rel="noreferrer">`openapi.json`</a> (synced directly from `go run ./cmd/watchpost openapi`)
- **Live instance interactive UI**: When `WATCHPOST_DOCS_ENABLED=true` (default), every Watchpost server exposes interactive API documentation at `GET /docs` and live JSON at `GET /openapi.json`.
:::

## Raw Streaming, Download & Infrastructure Routes

These routes are registered directly on the Chi router (`internal/api/server.go`, `internal/api/routes_gateway.go`) outside Huma's JSON envelope so large binary payloads stream with `O(1)` memory:

| Method | Path | Auth / Role | Purpose |
| :--- | :--- | :--- | :--- |
| `GET` | `/healthz` | Public | Liveness probe (`{"status":"ok","version":"..."}`). |
| `GET` | `/readyz` | Public | Readiness probe; pings SQLite (`200 ready` or `503 unavailable`). |
| `GET` | `/metrics` | Authenticated (`403` for scoped `wpk_` keys), or Public if `WATCHPOST_METRICS_PUBLIC=true` | Prometheus metrics scrape endpoint. |
| `GET` / `HEAD` | `/d/{token}` | Public (opaque `wpd_...` token) | Built-in signed download vault; HTTP Range resume, range-safe hit counting, sandboxed headers. |
| `POST` | `/api/v1/rules/{id}/ingest` | `operator` (or scoped `wpk_` key) | Streaming `multipart/form-data` or `application/octet-stream` ingest into CAS Blob Vault. |
| `GET` | `/api/v1/deliveries/{id}/attachments/{index}/download` | `viewer` Bearer token or `?ticket=` (60s HMAC ticket) | Stream retained CAS attachment with hardened download headers. |
| `GET` | `/docs` | Public (if `WATCHPOST_DOCS_ENABLED=true`) | Built-in interactive OpenAPI documentation UI. |
| `GET` | `/openapi.json` | Public (if `WATCHPOST_DOCS_ENABLED=true`) | Live Huma-generated OpenAPI 3.1 JSON schema. |

---

## OpenAPI 3.1 Endpoints (56 Paths · 72 Operations)

### Auth & API Keys (12 Operations)

| Method | Path | Min Role | Operation ID | Summary |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/auth/status` | Public | `auth-status` | Authentication, initialization, and setup-token status. |
| `POST` | `/api/v1/auth/setup` | Public (0 users) | `auth-setup` | Create initial administrator account (requires `setup_token` in production). |
| `POST` | `/api/v1/auth/login` | Public | `auth-login` | Sign in with username and password (returns `wps_...` session token). |
| `POST` | `/api/v1/auth/logout` | `operator` | `auth-logout` | Revoke current bearer session. |
| `GET` | `/api/v1/auth/me` | `viewer` | `auth-me` | Return current authenticated principal. |
| `PUT` | `/api/v1/auth/me` | `viewer` | `auth-update-me` | Update current user's display name, email, and avatar. |
| `GET` | `/api/v1/auth/oidc/providers` | Public | `auth-oidc-providers-public` | List enabled OIDC providers (`id`, `slug`, `name`) for sign-in UI. |
| `GET` | `/api/v1/auth/oidc/{slug}/start` | Public | `auth-oidc-start` | Start OIDC/OAuth2 PKCE S256 login flow. |
| `POST` | `/api/v1/auth/oidc/{slug}/callback` | Public | `auth-oidc-callback` | Complete OIDC callback, verify JWKS/claims, and issue Watchpost session. |
| `GET` | `/api/v1/api-keys` | `admin` | `api-keys-list` | List database-managed scoped API keys. |
| `POST` | `/api/v1/api-keys` | `admin` | `api-keys-create` | Create a scoped `wpk_` API key (raw token returned once). |
| `DELETE` | `/api/v1/api-keys/{id}` | `admin` | `api-keys-delete` | Revoke an API key. |

### Watch Sources (7 Operations)

| Method | Path | Min Role | Operation ID | Summary |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/watch-sources` | `viewer` | `watch-sources-list` | List configured watched directory sources. |
| `POST` | `/api/v1/watch-sources` | `operator` | `watch-sources-create` | Create a watched directory source (validated by `PathSandbox`). |
| `PUT` | `/api/v1/watch-sources/{id}` | `operator` | `watch-sources-update` | Update a watched directory source and reload watcher. |
| `DELETE` | `/api/v1/watch-sources/{id}` | `operator` | `watch-sources-delete` | Delete a watch source. |
| `POST` | `/api/v1/watch-sources/{id}/duplicate` | `operator` | `watch-sources-duplicate` | Duplicate a watch source (created disabled by default). |
| `POST` | `/api/v1/watch-sources/{id}/scan` | `operator` | `watch-sources-scan` | Run an on-demand lookback reconcile scan. |
| `POST` | `/api/v1/watch-sources/preview-match` | `viewer` | `watch-sources-preview-match` | Preview matching files, freshness, and renamed filenames on disk. |

### Channels (6 Operations)

| Method | Path | Min Role | Operation ID | Summary |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/channels` | `viewer` | `channels-list` | List unified outbound channels (secrets masked as `********`). |
| `POST` | `/api/v1/channels` | `operator` | `channels-create` | Create an outbound channel (secrets AES-256-GCM encrypted at rest). |
| `PUT` | `/api/v1/channels/{id}` | `operator` | `channels-update` | Update a channel (`********` preserves existing encrypted secret). |
| `DELETE` | `/api/v1/channels/{id}` | `operator` | `channels-delete` | Delete an outbound channel. |
| `POST` | `/api/v1/channels/{id}/duplicate` | `operator` | `channels-duplicate` | Duplicate a channel including encrypted credentials (disabled, non-default). |
| `POST` | `/api/v1/channels/{id}/test` | `operator` | `channels-test` | Verify connectivity or send a live test message (`test_recipient` for email). |

### Templates & Format Studio (11 Operations)

| Method | Path | Min Role | Operation ID | Summary |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/templates` | `viewer` | `templates-list` | List content templates (optional `?category=` filter). |
| `GET` | `/api/v1/templates/{id}` | `viewer` | `templates-get` | Get a single content template by ID. |
| `POST` | `/api/v1/templates` | `operator` | `templates-create` | Create a custom content template. |
| `PUT` | `/api/v1/templates/{id}` | `operator` | `templates-update` | Update a content template (records an immutable revision). |
| `DELETE` | `/api/v1/templates/{id}` | `operator` | `templates-delete` | Delete a non-builtin content template. |
| `POST` | `/api/v1/templates/{id}/duplicate` | `operator` | `templates-duplicate` | Duplicate a template (including built-ins) as an editable custom template. |
| `GET` | `/api/v1/templates/{id}/revisions` | `viewer` | `templates-revisions-list` | List historical revisions of a template. |
| `POST` | `/api/v1/templates/{id}/rollback` | `operator` | `templates-rollback` | Roll back a content template to a previous revision version. |
| `POST` | `/api/v1/templates/preview` | `viewer` | `templates-preview` | Render a template draft with sample context and detect undeclared variables. |
| `POST` | `/api/v1/composer/preview` | `viewer` | `composer-preview` | Preview formatted IM, Webhook, or S3 payloads without sending traffic. |
| `GET` | `/api/v1/composer/summary-fields` | `viewer` | `composer-summary-fields` | List available structured summary fields for IM channels. |

### Rules (7 Operations)

| Method | Path | Min Role | Operation ID | Summary |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/rules` | `viewer` | `rules-list` | List delivery rules and their 1..N fan-out actions. |
| `POST` | `/api/v1/rules` | `operator` | `rules-create` | Create a delivery rule with fan-out actions. |
| `PUT` | `/api/v1/rules/{id}` | `operator` | `rules-update` | Update a delivery rule and its actions. |
| `DELETE` | `/api/v1/rules/{id}` | `operator` | `rules-delete` | Delete a delivery rule. |
| `POST` | `/api/v1/rules/{id}/duplicate` | `operator` | `rules-duplicate` | Duplicate a rule and all its actions (created disabled). |
| `POST` | `/api/v1/rules/{id}/run` | `operator` (or scoped `wpk_`) | `rules-run` | Manually trigger a rule with optional `source_path`, `variables`, `recipients`, `url_override`, `dry_run`, and `Idempotency-Key`. |
| `POST` | `/api/v1/rules/validate-cron` | `operator` | `rules-validate-cron` | Validate a 5-field cron expression + timezone and return next 5 run times. |

### Deliveries & Events (7 Operations)

| Method | Path | Min Role | Operation ID | Summary |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/deliveries` | `viewer` | `deliveries-list` | List deliveries with `?status=`, `?rule_id=`, `?q=`, `?limit=`, `?offset=`. |
| `GET` | `/api/v1/deliveries/{id}` | `viewer` (or scoped `wpk_`) | `deliveries-get` | Inspect a delivery record and its attempt timeline (host snapshot paths stripped). |
| `POST` | `/api/v1/deliveries/{id}/retry` | `operator` | `deliveries-retry` | Re-enqueue a `failed` or `canceled` delivery. |
| `POST` | `/api/v1/deliveries/{id}/cancel` | `operator` | `deliveries-cancel` | Cancel a `pending` delivery. |
| `POST` | `/api/v1/deliveries/reap` | `operator` | `deliveries-reap` | Reclaim `running` deliveries whose worker leases have expired. |
| `POST` | `/api/v1/deliveries/{id}/attachments/{index}/ticket` | `operator` (or scoped `wpk_`) | `deliveries-attachment-ticket` | Issue a 60-second signed ticket for native browser attachment streaming. |
| `GET` | `/api/v1/events` | `viewer` | `events-list` | List observed filesystem events (matched and unmatched). |

### Settings, Storage & OIDC (14 Operations)

| Method | Path | Min Role | Operation ID | Summary |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/settings/branding` | `viewer` | `settings-branding-get` | Get global email branding settings. |
| `PUT` | `/api/v1/settings/branding` | `operator` | `settings-branding-put` | Update global email branding settings. |
| `PUT` | `/api/v1/settings/auth` | `admin` | `settings-auth-put` | Toggle `require_login` for trusted private networks (overridden if `WATCHPOST_REQUIRE_AUTH=true`). |
| `PUT` | `/api/v1/settings/delivery` | `admin` | `settings-delivery-put` | Toggle global dry-run mode. |
| `GET` | `/api/v1/settings/notifications` | `admin` | `settings-notifications-get` | Get bypass status notification settings. |
| `PUT` | `/api/v1/settings/notifications` | `admin` | `settings-notifications-put` | Update bypass status notification settings (`on_delivery_succeeded`, `on_delivery_failed`, `on_rule_auto_paused`, `dedupe_window_seconds`). |
| `GET` | `/api/v1/settings/export` | `admin` | `settings-export` | Export portable configuration bundle (all secrets redacted). |
| `POST` | `/api/v1/settings/import` | `admin` | `settings-import` | Import configuration bundle with name-based remapping and optional dry-run. |
| `GET` | `/api/v1/settings/oidc-providers` | `admin` | `oidc-providers-list` | List configured OIDC/OAuth2 providers (client secrets masked). |
| `POST` | `/api/v1/settings/oidc-providers` | `admin` | `oidc-providers-create` | Create an OIDC/OAuth2 login provider. |
| `PUT` | `/api/v1/settings/oidc-providers/{id}` | `admin` | `oidc-providers-update` | Update an OIDC provider (`********` preserves existing encrypted secret). |
| `DELETE` | `/api/v1/settings/oidc-providers/{id}` | `admin` | `oidc-providers-delete` | Delete an OIDC/OAuth2 login provider. |
| `GET` | `/api/v1/storage/stats` | `admin` | `storage-stats-get` | Inspect CAS Blob Vault blob counts, pinned counts, disk usage, and quota. |
| `POST` | `/api/v1/storage/gc` | `admin` | `storage-gc-run` | Run on-demand CAS Blob Vault and retention garbage collection. |

### Users & System Observability (8 Operations)

| Method | Path | Min Role | Operation ID | Summary |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/users` | `admin` | `users-list` | List local and OIDC-provisioned user accounts. |
| `POST` | `/api/v1/users` | `admin` | `users-create` | Create a user account (`viewer`, `operator`, or `admin`). |
| `PUT` | `/api/v1/users/{id}` | `admin` | `users-update` | Update user role, status, profile, or password (blocks demoting/disabling last active admin). |
| `DELETE` | `/api/v1/users/{id}` | `admin` | `users-delete` | Delete a user account (blocks self-deletion and deleting last active admin). |
| `GET` | `/api/v1/meta` | Public (extended when auth'd; `403` for scoped `wpk_`) | `meta-get` | Product version, drivers, dry-run flag (plus environment & watch roots when authenticated). |
| `GET` | `/api/v1/stats/queue` | `viewer` | `queue-stats` | Live queue depth by state (`staged`, `pending`, `retrying`, `running`, `failed`) and backlog age. |
| `GET` | `/api/v1/stats/analytics` | `viewer` | `analytics-stats` | Time-series delivery, attempt latency, driver, and event analytics (`?window=24h\|7d`). |
| `GET` | `/api/v1/audit-logs` | `admin` | `audit-logs-list` | List administrative and automated audit logs (`?entity_type=`, `?q=`, `?limit=`, `?offset=`). |

## Recipient delivery

Authenticated operators can call `POST /api/v1/deliveries/{id}/attachments/{index}/share` to preview (default), or pass `{"apply":true,"ttl_seconds":900}` to issue a link for a retained artifact. Rule-limited keys must match the delivery; ingest-only keys cannot issue links. Viewing `GET /share/{token}` does not count as downloading; the file streams through `GET /d/{token}`.
