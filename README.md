# Watchpost

English | [简体中文](README.zh-CN.md)

**Watchpost** is a single-binary, zero-dependency, self-hosted **File & Artifact Delivery Gateway** written in Go (`CGO_ENABLED=0`) with an embedded React console and pure-Go SQLite (`WAL`).

It ingests artifacts from local directories, scheduled collections, or HTTP API pushes, locks immutable Content-Addressable Storage (CAS) snapshots at enqueue time, streams uploads with `O(1)` memory (`<= 16 MiB` per worker), and delivers files plus signed download links to people (Email, Slack, Feishu, DingTalk, Discord, Telegram) and systems (S3-compatible object storage, Webhooks).

---

## Architecture

```mermaid
flowchart LR
    subgraph Ingest["Ingest Sources"]
        W["Watch Folders<br/>(fsnotify + SQLite watermark)"]
        S["Scheduled Collection<br/>(Timezone cron + freshness)"]
        A["HTTP Streaming Ingest<br/>(POST /api/v1/rules/{id}/ingest)"]
    end

    subgraph Core["Enqueue & Durable Queue"]
        CAS["CAS Blob Vault<br/>(<DataDir>/blobs/ + Pin GC)"]
        Q["SQLite WAL Queue<br/>(Atomic leases & retries)"]
    end

    subgraph Stage1["Stage 1 · Store / Sign"]
        S3["S3-Compatible Storage<br/>(Multipart > 32 MiB + SigV4 Presign)"]
        DL["Built-in Download Vault<br/>(GET /d/{token} · HTTP Range)"]
    end

    subgraph Stage2["Stage 2 · Notify"]
        EM["Email (5 drivers)<br/>SMTP · SendGrid · Resend · Mailgun · HTTP Mail"]
        IM["Instant Messaging (5 drivers)<br/>Slack · Feishu · DingTalk · Discord · Telegram"]
        WH["Webhook<br/>Envelope · JSON · Raw · Multipart + HMAC"]
    end

    W --> CAS
    S --> CAS
    A --> CAS
    CAS --> Q
    Q --> S3
    Q --> DL
    S3 -->|"download_url injected"| Stage2
    DL -->|"download_url injected"| Stage2
```

---

## Core Capabilities

### 1. Three Ingest Modes

- **Watch Folders (`file_change`)**: Combines `fsnotify` with configurable settle debouncing (`WATCHPOST_WATCHER_SETTLE_SECONDS`), bounded background SHA-256 hashing, and SQLite-persisted file state (`watch_file_states`, `last_reconciled_at`). Survives multi-hour or multi-day downtime without missed files or duplicate events on restart. Supports unified Glob (`*`, `?`, `**`), date tokens (`{YYYY}`, `{MM}`, `{DD}`, `{date-1}`), and explicit `regex:` matching, plus live disk match preview in the console.
- **Scheduled Collection (`schedule`)**: Timezone-aware cron rules bound to a watch folder with Glob/date attachment patterns. Supports `required: true` (fail loudly if no file matches instead of sending an empty notification) and `max_age_minutes` (reject stale files so yesterday's artifact is never sent as today's).
- **Scoped API Key HTTP Streaming Ingest (`POST /api/v1/rules/{id}/ingest` & `manual`)**: Accepts `multipart/form-data` or raw `application/octet-stream` (`X-Filename`) streamed directly into the CAS Blob Vault using database-managed `wpk_...` API keys (`POST /api/v1/api-keys` with `ingest_only: true` and optional `allowed_rule_ids` scoping). Supports `Idempotency-Key`, per-run `dry_run`, and runtime `variables` / `recipients` / `url_override` overrides.

### 2. CAS Blob Vault & Declarative GC

- Every matched or uploaded artifact is streamed once into `<DataDir>/blobs/<sha256[:2]>/<sha256>` (`0600`) at **enqueue time** rather than during worker retries.
- Fanning one artifact out to 5 channels and retrying 5 times stores **1 physical blob**, and source file rotations or deletions in the watched folder never corrupt in-flight deliveries.
- Garbage collection uses **declarative pinning** against active `staged`/`pending`/`running` deliveries (no mutable reference counters that can drift across crashes). GC runs automatically after startup, hourly in the background, and on demand via `POST /api/v1/storage/gc`, enforcing `WATCHPOST_STORAGE_RETENTION_DAYS` (default `30`) and `WATCHPOST_MAX_BLOB_DISK_BYTES` (default `10 GiB`).

### 3. Two-Stage `Store -> Notify` Pipeline & Signed Downloads

- **S3 Presigned URLs**: When a rule combines an `s3` storage action with Email, IM, or Webhook notifications, Watchpost automatically partitions execution: Stage 1 uploads the artifact to S3-compatible storage (streaming Multipart Upload for files `> 32 MiB`) and generates a SigV4 presigned GET URL (or `public_base_url`), then atomically releases Stage 2 notifications with `download_url` injected.
- **Built-in `/d/{token}` Download Vault**: For rules without S3, or when total email attachment size exceeds `WATCHPOST_MAX_ATTACHMENT_BYTES` (default `25 MiB`), Watchpost mints a SHA-256-hashed `wpd_...` download token bounded by TTL (`WATCHPOST_SIGNED_DOWNLOAD_TTL`, default `168h`) and optional `max_downloads`. Downloads stream via `http.ServeContent` with HTTP Range/resume support (range-safe download counting) and strict response headers (`Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`).

### 4. 12 Streaming Channel Drivers (`O(1)` Memory)

| Category | Drivers | Notes |
| :--- | :--- | :--- |
| **Email (5)** | `smtp`, `sendgrid`, `resend`, `mailgun`, `http_mail` | Streaming MIME / base64 / multipart attachments, `To`/`CC`/`BCC`/`Reply-To`, automatic download-link fallback above `max_attachment_bytes`, visual Block / Markdown / HTML template composer. |
| **Instant Messaging (5)** | `slack`, `feishu`, `dingtalk`, `discord`, `telegram` | Unified IM template workspace with live 5-platform card preview, native download buttons, and streaming file uploads on `discord` & `telegram` (atomic `sendMediaGroup` for multi-file Telegram deliveries). |
| **Object Storage (1)** | `s3` | Pure-Go SigV4 compatible with AWS S3, Cloudflare R2, MinIO, Backblaze B2 (`force_path_style` toggle supported); single PUT `<= 32 MiB`, 16 MiB-part Multipart Upload `> 32 MiB`, SigV4 presigned GET URLs, and `{YYYY}/{MM}/{DD}/{file.name}` key templates. |
| **Webhook (1)** | `webhook` | `envelope` (host paths stripped), `json_template`, `raw_file`, and `multipart` streaming payloads up to `WATCHPOST_MAX_WEBHOOK_BYTES` (default `2 GiB`) with optional HMAC-SHA256 signing and per-request `url_override`. |

---

## 60-Second Quickstart

### Option A: Single Binary

Download the archive for your OS/architecture from Releases, or build from source (Go 1.27+, Node 24+, pnpm 12+):

```bash
# Works on Linux, macOS, and Windows (or run `make build` on Unix)
node scripts/build.mjs
mkdir -p ./watch ./data
./bin/watchpost serve --watch-root ./watch --data-dir ./data --addr 127.0.0.1:8080
```

Open `http://127.0.0.1:8080` in your browser to create the initial administrator account, configure a watch folder, add a channel, and create your first delivery rule.

### Option B: Docker Compose

See [deploy/docker-compose.yml](deploy/docker-compose.yml) and [deploy/Dockerfile](deploy/Dockerfile):

```bash
cd deploy
mkdir -p watch
docker compose up -d
```

Watchpost runs as non-root UID/GID `10001:10001` on a read-only root filesystem with `/data` persisted in a named volume and `./watch` mounted read-only at `/watch`.

> **Production first-run setup**: Whenever `WATCHPOST_ENVIRONMENT=production` (including behind a local reverse proxy), Watchpost requires a bootstrap setup token and writes a one-time token to `/data/.setup.token` (unless `WATCHPOST_SETUP_TOKEN` is set). Read it with `docker compose exec watchpost cat /data/.setup.token` and enter it on `/setup`.

---

## CLI Commands

```bash
# Start all-in-one server (HTTP API + embedded Web UI + Watcher + Scheduler + Worker)
watchpost serve [--addr 0.0.0.0:8080] [--data-dir ./data] [--watch-root ./watch]

# Validate configuration, SQLite database, watch roots, and registered drivers
watchpost check [--data-dir ./data] [--watch-root ./watch]

# Create an account from the command line (automation or emergency recovery)
watchpost user create --username admin --password 'change-me-now' [--email admin@example.com] [--role admin|operator|viewer] [--data-dir ./data]

# Print the Huma-generated OpenAPI 3.1 schema JSON to stdout
watchpost openapi

# Print build version
watchpost version
```

---

## HTTP Streaming Ingest Example (`curl`)

Create an ingest-only API key (`wpk_...`) under **Settings -> API keys** (or via `POST /api/v1/api-keys` with `ingest_only: true` and optional `allowed_rule_ids`), then push artifacts directly from CI/CD pipelines, cron jobs, or upstream services:

### Multipart Upload (with variables, `url_override`, idempotency, and optional dry-run)

```bash
curl -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Idempotency-Key: release-2026-01-15-v1" \
  -F "file=@./dist/daily-report.pdf" \
  -F 'variables={"env":"production","release":"v1.0.0"}' \
  -F "url_override=https://hooks.example.com/custom-sink" \
  -F "dry_run=false"
```

### Raw Binary Stream (`application/octet-stream`)

```bash
curl -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Content-Type: application/octet-stream" \
  -H "X-Filename: nightly-backup.tar.gz" \
  -H "Idempotency-Key: backup-2026-01-15" \
  --data-binary @./nightly-backup.tar.gz
```

---

## Configuration Reference (`WATCHPOST_*`)

Precedence: **CLI flags > Environment variables (`WATCHPOST_*`) > Optional YAML file (`WATCHPOST_CONFIG`) > Defaults**.

| Environment Variable | Default | Description |
| :--- | :--- | :--- |
| `WATCHPOST_CONFIG` | *(empty)* | Optional path to a YAML configuration file. |
| `WATCHPOST_ENVIRONMENT` | `development` | Runtime environment: `development` or `production`. |
| `WATCHPOST_DATA_DIR` | `./data` | Directory for SQLite DB (`watchpost.sqlite3`), CAS `blobs/`, `.master.key`, and `.setup.token`. |
| `WATCHPOST_WATCH_ROOTS` | `./watch` | Comma-separated allowed watch directories (or `*` to allow all except `DataDir`). |
| `WATCHPOST_HTTP_ADDR` | `0.0.0.0:8080` | HTTP listen address (`host:port`). |
| `WATCHPOST_WEB_ORIGIN` | *(empty)* | External public origin (e.g. `https://watchpost.example.com`) for OIDC callbacks and `/d/{token}` URLs. |
| `WATCHPOST_CORS_ORIGINS` | `http://localhost:5173` | Comma-separated allowed CORS origins. |
| `WATCHPOST_DOCS_ENABLED` | `true` | Enable interactive OpenAPI documentation routes. |
| `WATCHPOST_LOG_LEVEL` | `info` | Log level: `debug`, `info`, `warn`, `error`. |
| `WATCHPOST_LOG_FORMAT` | `auto` | Log format: `auto`, `json`, or `text`. |
| `WATCHPOST_SQLITE_BUSY_TIMEOUT_MS` | `15000` | SQLite busy timeout in milliseconds. |
| `WATCHPOST_SQLITE_READ_CONNS` | `4` | Max open connections in the concurrent SQLite read pool. |
| `WATCHPOST_QUEUE_CONCURRENCY` | `4` | Concurrent delivery worker goroutines. |
| `WATCHPOST_QUEUE_BATCH_SIZE` | `16` | Maximum deliveries claimed per poll cycle. |
| `WATCHPOST_QUEUE_POLL_INTERVAL` | `2s` | Queue polling interval. |
| `WATCHPOST_QUEUE_LEASE_DURATION` | `120s` | Worker lease duration before a stalled delivery is reaped. |
| `WATCHPOST_QUEUE_HEARTBEAT_INTERVAL` | `20s` | Lease renewal interval (must be `< WATCHPOST_QUEUE_LEASE_DURATION`). |
| `WATCHPOST_QUEUE_MAX_ATTEMPTS` | `5` | Maximum delivery retry attempts before marking failed. |
| `WATCHPOST_WATCHER_BACKEND` | `auto` | Directory watcher backend: `auto`, `native`, or `polling`. |
| `WATCHPOST_WATCHER_SETTLE_SECONDS` | `5` | Default file settle debounce window (seconds) before dispatching. |
| `WATCHPOST_WATCHER_RECONCILE_INTERVAL` | `60s` | Periodic directory reconciliation interval. |
| `WATCHPOST_WATCHER_RECONCILE_LOOKBACK` | `5m` | Lookback window for manual scans. |
| `WATCHPOST_MAX_ATTACHMENT_BYTES` | `26214400` (25 MiB) | Default email attachment cap before falling back to signed download links. |
| `WATCHPOST_MAX_WEBHOOK_BYTES` | `2147483648` (2 GiB) | Maximum streaming payload size for `webhook` deliveries. |
| `WATCHPOST_MAX_INGEST_BYTES` | `2147483648` (2 GiB) | Maximum artifact size accepted by `POST /api/v1/rules/{id}/ingest`. |
| `WATCHPOST_MAX_BLOB_DISK_BYTES` | `10737418240` (10 GiB) | Disk quota enforced by the CAS Blob Vault garbage collector. |
| `WATCHPOST_SIGNED_DOWNLOAD_TTL` | `168h` | Default expiry duration for built-in `/d/{token}` signed download links. |
| `WATCHPOST_STORAGE_RETENTION_DAYS` | `30` | Retention window (days) for deliveries, file events, sessions, signed downloads, audit logs, and unpinned blobs. |
| `WATCHPOST_MAIL_FROM_ADDRESS` | `watchpost@localhost` | Fallback sender email address. |
| `WATCHPOST_MAIL_FROM_NAME` | `Watchpost` | Fallback sender display name. |
| `WATCHPOST_DEFAULT_TIMEZONE` | `UTC` | Default IANA timezone for scheduled rules and date tokens. |
| `WATCHPOST_DRY_RUN` | `false` | Global simulation mode (disallowed when `WATCHPOST_ENVIRONMENT=production`). |
| `WATCHPOST_WEBHOOK_ALLOW_PRIVATE` | `false` | Allow outbound requests to private/loopback/link-local IPs (opt-in only for trusted internal networks). |
| `WATCHPOST_WEBHOOK_ALLOWED_HOSTS` | *(empty)* | Optional comma-separated allowlist of outbound hostnames. |
| `WATCHPOST_OUTBOUND_ALLOW_ENV_PROXY` | `false` | Allow `HTTP_PROXY`/`HTTPS_PROXY` env vars for outbound clients (disabled by default to prevent SSRF bypass). |
| `WATCHPOST_MASTER_KEY` | *(auto-generated)* | Optional 32-byte key (base64 or hex) for AES-256-GCM secret encryption; defaults to `<DataDir>/.master.key`. |
| `WATCHPOST_API_TOKEN` | *(empty)* | Optional static admin bearer token (prefer database-managed scoped `wpk_` API keys). |
| `WATCHPOST_REQUIRE_AUTH` | `false` | Require authentication even when auth is otherwise optional. |
| `WATCHPOST_SETUP_TOKEN` | *(auto in prod)* | Explicit bootstrap token required by `/api/v1/auth/setup`. |
| `WATCHPOST_TRUSTED_PROXIES` | *(empty)* | Comma-separated proxy IPs/CIDRs trusted to supply `X-Forwarded-For` for client IP login lockout. |
| `WATCHPOST_METRICS_PUBLIC` | `false` | Expose `/metrics` without authentication (`false` requires an authenticated session/token). |
| `WATCHPOST_SESSION_TTL` | `72h` | Web console session cookie lifetime. |
| `WATCHPOST_LOGIN_MAX_FAILURES` | `5` | Consecutive failed login attempts before temporary IP lockout. |
| `WATCHPOST_LOGIN_LOCKOUT` | `15m` | Duration of temporary login lockout after repeated failures. |

---

## Security Boundaries

- **Filesystem Sandbox (`PathSandbox`)**: Every watched directory, attachment Glob, and manual trigger path is canonicalized with `EvalSymlinks` + `Abs` and re-checked at `blob.PutFile` open time. `WATCHPOST_DATA_DIR` (containing `.master.key`, `.setup.token`, and `watchpost.sqlite3`) is unconditionally denied even when `WATCHPOST_WATCH_ROOTS="*"`.
- **SSRF Protection (`SSRFPolicy`)**: All outbound HTTP, S3, OIDC, and SMTP dials validate resolved IP addresses inside `net.Dialer.Control`, blocking loopback, private RFC1918/ULA, link-local, and cloud metadata ranges by default. Environment HTTP proxies and automatic HTTP redirects are disabled by default.
- **Secret Encryption & Redaction**: Channel credentials and OIDC client secrets are encrypted at rest with AES-256-GCM, excluded from frozen delivery snapshots, decrypted only at send time, and never logged or stored in `delivery_attempts`.
- **Authentication, OIDC & Scoped Keys**: Pre-setup APIs remain closed until an admin is initialized (always gated by `.setup.token` in `production` mode, including behind reverse proxies). OIDC enforces JWKS signature verification (rejecting `alg: none`), validates `exp`/`iss`/`aud`/`nonce` and `redirect_uri` origins, and requires `email_verified: true` before linking existing local accounts. Ingest-only (`ingest_only: true`) and rule-scoped `wpk_` API keys are strictly restricted to `/ingest`, `/run`, and `/deliveries/{id}` (returning `403` on management APIs, `/api/v1/meta`, and `/metrics`).

For vulnerability reporting, see [SECURITY.md](SECURITY.md).

---

## Community & License

- [Contributing Guide](CONTRIBUTING.md)
- [Code of Conduct](CODE_OF_CONDUCT.md)
- [Security Policy](SECURITY.md)
- Licensed under the [Apache License 2.0](LICENSE).
