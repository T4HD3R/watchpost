---
description: "Complete Watchpost configuration reference covering all server environment variables, precedence rules, startup validation, and an annotated production watchpost.yaml."
---

# Configuration Reference

Watchpost requires zero external services and boots out of the box with single-machine defaults. Every option can be configured through environment variables or an optional YAML file (`internal/config/config.go`).

## Configuration Precedence

Higher layers override lower layers:

```text
CLI flags (--addr, --data-dir, --watch-root)
  > Environment variables (WATCHPOST_*)
    > Optional YAML file (WATCHPOST_CONFIG)
      > Built-in defaults
```

## Startup Validation Rules

Watchpost fails fast on invalid startup configuration (`Config.Validate()`):

- `data_dir` must be non-empty and `watch_roots` must contain at least one directory (or `*`).
- `queue_concurrency`, `queue_batch_size`, and `queue_max_attempts` must be `>= 1`.
- `queue_heartbeat_interval` **must be strictly less than** `queue_lease_duration`.
- `max_attachment_bytes`, `max_webhook_bytes`, `max_blob_disk_bytes`, and `max_ingest_bytes` must be `> 0`.
- `default_timezone` must be a valid IANA timezone name (embedded `time/tzdata` is compiled into the binary).
- `WATCHPOST_DRY_RUN=true` is **forbidden** when `WATCHPOST_ENVIRONMENT=production`.

---

## Complete Environment Variable Table

### Core Runtime & HTTP

| Environment Variable | YAML Key | Default | Description |
| :--- | :--- | :--- | :--- |
| `WATCHPOST_CONFIG` | *(n/a)* | *(empty)* | Optional path to a YAML configuration file. |
| `WATCHPOST_ENVIRONMENT` | `environment` | `development` | Runtime mode: `development` or `production`. |
| `WATCHPOST_DATA_DIR` | `data_dir` | `./data` | Directory for `watchpost.sqlite3`, CAS `blobs/`, `.master.key`, and `.setup.token`. |
| `WATCHPOST_WATCH_ROOTS` | `watch_roots` | `./watch` | Comma-separated allowed watch roots (or `*` to allow all directories except `DataDir`). |
| `WATCHPOST_TRANSFER_CONCURRENCY` | `transfer_concurrency` | `32` | Concurrent raw transfer slots (1–65536); saturation returns 429 and Retry-After. |
| `WATCHPOST_HTTP_ADDR` | `http_addr` | `127.0.0.1:8080` | HTTP listen address (`host:port`). |
| `WATCHPOST_WEB_ORIGIN` | `web_origin` | *(empty)* | External public origin (e.g. `https://watchpost.example.com`) for `/d/{token}` links, delivery detail links, and OIDC redirect validation. |
| `WATCHPOST_CORS_ORIGINS` | `cors_origins` | `http://localhost:5173` | Comma-separated allowed CORS origins (or `*`). |
| `WATCHPOST_DOCS_ENABLED` | `docs_enabled` | `true` | Serve interactive `/docs` and `/openapi.json` routes. |
| `WATCHPOST_LOG_LEVEL` | `log_level` | `info` | Structured log level: `debug`, `info`, `warn`, or `error`. |
| `WATCHPOST_LOG_FORMAT` | `log_format` | `auto` | Log format: `auto`, `json`, or `text`. (`json` emits `slog.JSONHandler`; `auto`/`text` emit key-value text.) |
| `WATCHPOST_DEFAULT_TIMEZONE` | `default_timezone` | `UTC` | Default IANA timezone for scheduled rules, date tokens, and email/IM timestamps. |
| `WATCHPOST_DRY_RUN` | `dry_run` | `false` | Global simulation switch (disallowed in `production`). |

### SQLite & Queue Workers

| Environment Variable | YAML Key | Default | Description |
| :--- | :--- | :--- | :--- |
| `WATCHPOST_SQLITE_BUSY_TIMEOUT_MS` | `sqlite_busy_timeout_ms` | `15000` | SQLite `busy_timeout` pragma in milliseconds. |
| `WATCHPOST_SQLITE_READ_CONNS` | `sqlite_read_conns` | `4` | Max open connections in the concurrent read-only SQLite pool. |
| `WATCHPOST_QUEUE_CONCURRENCY` | `queue_concurrency` | `4` | Concurrent delivery worker goroutines. |
| `WATCHPOST_QUEUE_BATCH_SIZE` | `queue_batch_size` | `16` | Maximum deliveries claimed per poll cycle. |
| `WATCHPOST_QUEUE_POLL_INTERVAL` | `queue_poll_interval` | `2s` | Queue polling interval (also woken immediately on enqueue and Stage 1 completion). |
| `WATCHPOST_QUEUE_LEASE_DURATION` | `queue_lease_duration` | `120s` | Worker lease duration before a stalled delivery is reclaimed. |
| `WATCHPOST_QUEUE_HEARTBEAT_INTERVAL` | `queue_heartbeat_interval` | `20s` | Lease renewal interval (must be `< WATCHPOST_QUEUE_LEASE_DURATION`). |
| `WATCHPOST_QUEUE_MAX_ATTEMPTS` | `queue_max_attempts` | `5` | Default maximum retry attempts per delivery. |

### Directory Watcher

| Environment Variable | YAML Key | Default | Description |
| :--- | :--- | :--- | :--- |
| `WATCHPOST_WATCHER_BACKEND` | `watcher_backend` | `auto` | Watcher backend: `auto` (`fsnotify` + fallback), `native`, or `polling`. |
| `WATCHPOST_WATCHER_SETTLE_SECONDS` | `watcher_settle_seconds` | `5` | Default file settle debounce window (seconds) before dispatching. |
| `WATCHPOST_WATCHER_RECONCILE_INTERVAL` | `watcher_reconcile_interval` | `60s` | Periodic persistent-watermark directory reconciliation interval. |
| `WATCHPOST_WATCHER_RECONCILE_LOOKBACK` | `watcher_reconcile_lookback` | `5m` | Default lookback window for manual on-demand scans (`POST /watch-sources/{id}/scan`). |

### Payload Limits, CAS Storage & Mail Defaults

| Environment Variable | YAML Key | Default | Description |
| :--- | :--- | :--- | :--- |
| `WATCHPOST_MAX_ATTACHMENT_BYTES` | `max_attachment_bytes` | `26214400` (`25 MiB`) | Global fallback threshold used by the queue planner when deciding whether to auto-mint `/d/{token}` download links for email channels without an explicit `max_attachment_bytes`. Note: the email delivery drivers themselves default to `25 MiB` when channel `max_attachment_bytes` is unset—set `max_attachment_bytes` on the channel too when raising this threshold. |
| `WATCHPOST_MAX_WEBHOOK_BYTES` | `max_webhook_bytes` | `2147483648` (`2 GiB`) | Maximum streaming payload size for `webhook` deliveries. |
| `WATCHPOST_MAX_INGEST_BYTES` | `max_ingest_bytes` | `2147483648` (`2 GiB`) | Maximum artifact size accepted by `POST /api/v1/rules/{id}/ingest`. |
| `WATCHPOST_MAX_BLOB_DISK_BYTES` | `max_blob_disk_bytes` | `10737418240` (`10 GiB`) | CAS Blob Vault disk quota enforced by garbage collection. |
| `WATCHPOST_SIGNED_DOWNLOAD_TTL` | `signed_download_ttl` | `168h` (`7d`) | Default expiry lifetime for built-in `/d/{token}` download links. |
| `WATCHPOST_STORAGE_RETENTION_DAYS` | `storage_retention_days` | `30` | Retention days for deliveries, file events, expired sessions/downloads, audit logs, and unpinned blobs. |
| `WATCHPOST_MAIL_FROM_ADDRESS` | `mail_from_address` | `watchpost@localhost` | Fallback sender email address. |
| `WATCHPOST_MAIL_FROM_NAME` | `mail_from_name` | `Watchpost` | Fallback sender display name. |

### Security, SSRF, Auth & Observability

| Environment Variable | YAML Key | Default | Description |
| :--- | :--- | :--- | :--- |
| `WATCHPOST_WEBHOOK_ALLOW_PRIVATE` | `webhook_allow_private` | `false` | Allow outbound HTTP/S3/OIDC/SMTP dials to private, loopback, and link-local IPs. Keep `false` on untrusted networks. |
| `WATCHPOST_WEBHOOK_ALLOWED_HOSTS` | `webhook_allowed_hosts` | *(empty)* | Comma-separated hostname allowlist (supports exact hosts and `*.domain.internal` wildcards) exempt from non-public IP blocking. |
| `WATCHPOST_OUTBOUND_ALLOW_ENV_PROXY` | `outbound_allow_env_proxy` | `false` | Allow `HTTP_PROXY`/`HTTPS_PROXY` environment variables on outbound clients (disabled by default to prevent SSRF bypass). |
| `WATCHPOST_MASTER_KEY` | `master_key` | *(auto-generated)* | Optional 32-byte key (standard base64, raw URL base64, or 64-char hex) for AES-256-GCM encryption; persisted at `<DataDir>/.master.key` if omitted. |
| `WATCHPOST_API_TOKEN` | `api_token` | *(empty)* | Optional static admin bearer token (prefer scoped `wpk_` API keys). |
| `WATCHPOST_REQUIRE_AUTH` | `require_auth` | `false` | Hard switch forcing authentication even if UI `settings.auth.require_login` is toggled off. |
| `WATCHPOST_SETUP_TOKEN` | `setup_token` | *(auto in prod)* | Explicit bootstrap setup token required by `POST /api/v1/auth/setup`. |
| `WATCHPOST_TRUSTED_PROXIES` | `trusted_proxies` | *(empty)* | Comma-separated proxy IPs/CIDRs trusted to supply `X-Forwarded-For` / `X-Real-IP`. |
| `WATCHPOST_METRICS_PUBLIC` | `metrics_public` | `false` | Expose `/metrics` without authentication (`false` requires a non-scoped bearer token). |
| `WATCHPOST_SESSION_TTL` | `session_ttl` | `72h` | Lifetime of opaque `wps_...` user sessions. |
| `WATCHPOST_LOGIN_MAX_FAILURES` | `login_max_failures` | `5` | Consecutive failed login attempts per `(username, client_ip)` before temporary lockout. |
| `WATCHPOST_LOGIN_LOCKOUT` | `login_lockout` | `15m` | Temporary lockout duration after exceeding `WATCHPOST_LOGIN_MAX_FAILURES`. |

---

## Annotated `watchpost.yaml` Example

Point Watchpost at a YAML file with `WATCHPOST_CONFIG=/etc/watchpost/watchpost.yaml`:

```yaml
# Runtime & HTTP
environment: production
data_dir: /var/lib/watchpost/data
watch_roots:
  - /srv/reports
  - /srv/exports
http_addr: 127.0.0.1:8080
web_origin: https://watchpost.example.com
cors_origins:
  - https://watchpost.example.com
docs_enabled: true
log_level: info
log_format: json
default_timezone: UTC

# SQLite & Delivery Queue
sqlite_busy_timeout_ms: 15000
sqlite_read_conns: 4
queue_concurrency: 4
queue_batch_size: 16
queue_poll_interval: 2s
queue_lease_duration: 120s
queue_heartbeat_interval: 20s
queue_max_attempts: 5

# Directory Watcher
watcher_backend: auto
watcher_settle_seconds: 5
watcher_reconcile_interval: 60s
watcher_reconcile_lookback: 5m

# Limits, Retention & Mail Fallbacks
max_attachment_bytes: 26214400       # 25 MiB
max_webhook_bytes: 2147483648        # 2 GiB
max_ingest_bytes: 2147483648         # 2 GiB
max_blob_disk_bytes: 10737418240     # 10 GiB
signed_download_ttl: 168h            # 7 days
storage_retention_days: 30
mail_from_address: reports@example.com
mail_from_name: Watchpost Reports

# Security & Auth
webhook_allow_private: false
webhook_allowed_hosts:
  - smtp.internal.example
  - minio.internal.example
outbound_allow_env_proxy: false
trusted_proxies:
  - 127.0.0.1/32
  - "::1/128"
metrics_public: false
require_auth: true
session_ttl: 72h
login_max_failures: 5
login_lockout: 15m
```
