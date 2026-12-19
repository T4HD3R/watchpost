# Changelog

All notable changes to **Watchpost** are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0] - 2026-12-18

First public v1.0 release of **Watchpost** — a single-binary, zero-dependency, self-hosted File & Artifact Delivery Gateway.

### Added

- **Single-Binary Core & Embedded Console**:
  - Pure-Go (`CGO_ENABLED=0`) executable bundling the HTTP API (Huma v2 OpenAPI 3.1), embedded React 19 Web Console (English & Simplified Chinese built-in), directory watcher, timezone-aware cron scheduler, worker pool, and maintenance loop.
  - Pure-Go SQLite (`modernc.org/sqlite`) in `WAL` mode with physically separated writer (`1` conn) and concurrent reader pools, automatic `goose/v3` migrations, and atomic queue state transitions (`Claim`, `RenewLease`, `Complete`, `ScheduleRetry`, `MarkFailed`, `Cancel`, `ReapExpired`).
- **Three Ingest Modes**:
  - **Watch Folders (`file_change`)**: `fsnotify` + automatic polling fallback, configurable settle debouncing, bounded background SHA-256 hashing pool, persistent SQLite file watermarks (`watch_file_states`, `last_reconciled_at`) for downtime catch-up without duplicates, unified Glob + date tokens (`{YYYY}`, `{MM}`, `{DD}`, `{date-1}`) + `regex:` matching, and live disk match preview (`POST /api/v1/watch-sources/preview-match`).
  - **Scheduled Collection (`schedule`)**: 5-field timezone-aware cron rules with `required: true`, `latest_only: true`, `max_age_minutes` freshness enforcement, non-destructive regex rename mapping, and downtime flood protection (fires at most the latest missed slot).
  - **HTTP Streaming Ingest & Manual Runs**: `POST /api/v1/rules/{id}/ingest` accepting `multipart/form-data` or raw `application/octet-stream` (`X-Filename`) up to `2 GiB` with `Idempotency-Key` replay safety, `dry_run`, and runtime `variables` / `recipients` / `url_override` overrides, plus `POST /api/v1/rules/{id}/run`.
- **CAS Blob Vault, `O(1)` Streaming & Declarative GC**:
  - Enqueue-time content-addressed snapshots under `<DataDir>/blobs/<sha256[:2]>/<sha256>` (`0600`) with instant SHA-256 deduplication and `<= 16 MiB` streaming worker memory ceiling.
  - 4-stage declarative pin-based garbage collector enforcing `WATCHPOST_STORAGE_RETENTION_DAYS` (default `30`) and `WATCHPOST_MAX_BLOB_DISK_BYTES` (default `10 GiB`), runnable on demand via `POST /api/v1/storage/gc`.
- **Two-Stage `Store -> Notify` Pipeline & Signed Downloads**:
  - Automatic partitioning when a rule combines `s3` storage with Email, IM, or Webhook notifications: Stage 1 uploads and mints SigV4 presigned GET URLs (or `public_base_url`), then atomically unlocks Stage 2 with `download_url` injected.
  - Built-in `/d/{token}` Download Vault (`wpd_...` SHA-256 hashed tokens) streaming via `http.ServeContent` with HTTP Range resume, range-safe download counting, and hardened browser sandboxing headers (`Content-Disposition: attachment`, `X-Content-Type-Options: nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`).
  - Automatic email attachment degradation to styled signed-download callouts whenever binary attachments exceed `max_attachment_bytes` (default `25 MiB`).
- **12 Streaming Channel Drivers**:
  - **Email (5)**: `smtp`, `resend`, `sendgrid`, `mailgun`, `http_mail` with visual Block / Markdown / HTML composer, template revisions & rollback, and global branding.
  - **Instant Messaging (5)**: `slack`, `feishu`, `dingtalk`, `discord`, `telegram` with unified Format Studio 5-platform preview, native download buttons, and streaming uploads on `discord` & `telegram` (including atomic `sendMediaGroup`).
  - **Object Storage (1)**: Pure-Go SigV4 `s3` driver (AWS S3, Cloudflare R2, MinIO, Backblaze B2) with single PUT `<= 32 MiB`, 16 MiB multipart uploads `> 32 MiB`, and date/variable object key templates.
  - **Webhook (1)**: `envelope` (host paths stripped), `json_template`, `raw_file`, and `multipart` streaming payloads up to `2 GiB` with Bearer, Basic, Header, OAuth2 client-credentials (auto-refresh on 401), and HMAC-SHA256 signing.
- **Security, Identity & Observability**:
  - Symlink-resolved `PathSandbox` (unconditionally denying `DataDir` even with `WATCHPOST_WATCH_ROOTS="*"`), dial-time `SSRFPolicy` across HTTP/S3/OIDC/SMTP (env proxy & redirects disabled by default), and AES-256-GCM credential encryption at rest.
  - Local bcrypt auth with per-`(username, ip)` login lockout and `WATCHPOST_TRUSTED_PROXIES`, production `.setup.token` bootstrap enforcement, JWKS-verified OIDC (`RS256`/`ES256`, PKCE `S256`, `email_verified == true` linking), RBAC (`viewer`/`operator`/`admin`), and database-managed rule-scoped `wpk_` API keys.
  - `/healthz`, `/readyz`, `/metrics` (8 `watchpost_*` Prometheus metrics), bypass status notifications, administrative audit logs, portable config export/import, multi-arch Docker images (`ghcr.io/t4hd3r/watchpost`), and VitePress documentation site.

[1.0.0]: https://github.com/T4HD3R/watchpost/releases/tag/v1.0.0
