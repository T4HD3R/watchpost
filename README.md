<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/brand/watchpost-lockup-dark.svg" />
  <source media="(prefers-color-scheme: light)" srcset="assets/brand/watchpost-lockup-light.svg" />
  <img alt="Watchpost" src="assets/brand/watchpost-lockup-light.svg" height="60" />
</picture>

<h3>Single-binary, zero-dependency, self-hosted File &amp; Artifact Delivery Gateway</h3>

<p>
  Ingest files from watch folders, cron schedules, or HTTP streams. Lock immutable CAS snapshots at enqueue time,<br/>
  stream multi-GB uploads with <code>O(1)</code> memory, and deliver artifacts plus signed download links to people and systems.
</p>

<p>
  <a href="https://github.com/T4HD3R/watchpost/releases"><img src="https://img.shields.io/github/v/release/T4HD3R/watchpost?color=186066&label=Release" alt="Release" /></a>
  <a href="https://github.com/T4HD3R/watchpost/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/T4HD3R/watchpost/ci.yml?branch=main&label=CI" alt="CI Status" /></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.27+" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-186066" alt="Apache 2.0 License" /></a>
  <a href="https://t4hd3r.github.io/watchpost/"><img src="https://img.shields.io/badge/Docs-GitHub_Pages-186066" alt="Documentation" /></a>
  <a href="https://github.com/T4HD3R/watchpost/pkgs/container/watchpost"><img src="https://img.shields.io/badge/GHCR-multi--arch-186066?logo=docker&logoColor=white" alt="GHCR Image" /></a>
</p>

<p>
  <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
</p>

<p>
  <a href="https://t4hd3r.github.io/watchpost/">Documentation</a> ·
  <a href="https://t4hd3r.github.io/watchpost/guide/quickstart.html">Quickstart</a> ·
  <a href="https://t4hd3r.github.io/watchpost/guide/architecture.html">Architecture</a> ·
  <a href="https://t4hd3r.github.io/watchpost/channels/overview.html">12 Channels</a> ·
  <a href="https://t4hd3r.github.io/watchpost/api/streaming-ingest.html">API Ingest</a> ·
  <a href="https://t4hd3r.github.io/watchpost/operations/security.html">Security</a>
</p>

</div>

---

## Why Watchpost?

Almost every engineering and ops team ends up running brittle file-shipping glue scripts—a cron job calling `mailx`, an `inotifywait` shell loop, or a CI step piping binaries to `curl`—until the day a report gets sent half-written, a 400 MiB archive OOM-kills the container, a restart duplicates 50 alerts, or a 30 MiB PDF bounces off SMTP.

**Watchpost** replaces that entire class of fragile glue with **one static Go binary (`CGO_ENABLED=0`)** bundling an embedded React console, pure-Go SQLite (`WAL`), a Content-Addressable Storage (CAS) Blob Vault, and 12 streaming delivery drivers:

| Challenge | Ad-hoc Cron / Bash Scripts | Heavy Brokers & Workflow Engines | **Watchpost** |
| :--- | :--- | :--- | :--- |
| **Deployment footprint** | Scattered scripts & crontabs | Redis + Postgres + Workers + UI | **1 binary, 0 external deps** |
| **Half-written & stale files** | Silent corruption or yesterday's report | DIY custom logic | **Settle debounce, `required: true`, `max_age_minutes`** |
| **Multi-GB artifacts** | OOM or 25 MiB SMTP hard bounce | Manual S3 presign plumbing | **`O(1)` streaming (`<= 16 MiB`/worker) + automatic S3 or `/d/{token}` links** |
| **Retries after source rotation** | Source deleted/overwritten mid-retry | Complex external staging | **Enqueue-time SHA-256 CAS snapshot + pin-based GC** |
| **Security boundaries** | Secrets in shell env; no SSRF/path guard | High ops setup overhead | **`PathSandbox`, dial-time `SSRFPolicy`, AES-256-GCM, scoped `wpk_` keys** |

---

## Architecture

```mermaid
flowchart LR
    subgraph Ingest["3 Ingest Modes"]
        W["Watch Folders<br/>fsnotify + SQLite watermark"]
        S["Scheduled Collection<br/>Timezone cron + freshness"]
        A["HTTP Streaming Ingest<br/>POST /api/v1/rules/{id}/ingest"]
    end

    subgraph Core["Enqueue & Durable Queue"]
        CAS["CAS Blob Vault<br/>&lt;DataDir&gt;/blobs/ + Pin GC"]
        Q["SQLite WAL Queue<br/>Atomic leases &amp; retries"]
    end

    subgraph Stage1["Stage 1 · Store / Sign"]
        S3["S3-Compatible Storage<br/>Multipart &gt; 32 MiB + SigV4 Presign"]
        DL["Built-in Download Vault<br/>GET /d/{token} · HTTP Range"]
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

- **Snapshot once, fan out everywhere**: Artifacts stream into `<DataDir>/blobs/<sha256[:2]>/<sha256>` (`0600`) at enqueue time. Fanning 1 file to 5 channels and retrying 5 times stores **1 physical blob**, protected by declarative SQL pinning (no mutable refcounts that drift across crashes).
- **Automatic Two-Stage `Store -> Notify`**: Combining an `s3` action with Email, IM, or Webhook in one rule automatically runs Stage 1 upload + SigV4 presigned GET URL generation first, then atomically releases Stage 2 with `download_url` injected. Without S3, Watchpost mints built-in `/d/{token}` Range-resumable download links automatically.

---

## Three Ingest Modes

1. **Watch Folders (`file_change`)**: `fsnotify` with automatic polling fallback, configurable settle debouncing (`WATCHPOST_WATCHER_SETTLE_SECONDS`), bounded background SHA-256 hashing, and SQLite-persisted `watch_file_states` watermarks so multi-day downtime catches up cleanly without duplicate blasts. Supports Glob (`*`, `?`, `**`), date tokens (`{YYYY}`, `{MM}`, `{DD}`, `{date-1}`), `regex:`, and live disk match preview.
2. **Scheduled Collection (`schedule`)**: 5-field timezone-aware cron rules with `required: true` (fail loudly instead of sending empty alerts), `max_age_minutes` freshness checks, `latest_only: true`, and non-destructive regex rename mapping.
3. **HTTP Streaming Ingest & Manual Runs (`POST /api/v1/rules/{id}/ingest`)**: Stream `multipart/form-data` or raw `application/octet-stream` (`X-Filename`) up to `2 GiB` directly into CAS using rule-scoped `wpk_...` API keys (`ingest_only: true`, `allowed_rule_ids`), with `Idempotency-Key` replay safety, `dry_run`, and runtime `variables` / `recipients` / `url_override`.

---

## 12 Streaming Channel Drivers

| Category | Drivers | Highlights |
| :--- | :--- | :--- |
| **Email (5)** | `smtp`, `resend`, `sendgrid`, `mailgun`, `http_mail` | `O(1)` streaming MIME / Base64 / multipart attachments, `To`/`CC`/`BCC`/`Reply-To`, visual Block / Markdown / HTML composer with revisions, automatic download-link fallback above `25 MiB`. |
| **Instant Messaging (5)** | `slack`, `feishu`, `dingtalk`, `discord`, `telegram` | Unified Format Studio with live 5-platform preview, native download buttons, and streaming file uploads on `discord` & `telegram` (atomic `sendMediaGroup` for multi-file Telegram sends). |
| **Object Storage (1)** | `s3` | Pure-Go SigV4 for AWS S3, Cloudflare R2, MinIO, Backblaze B2 (`force_path_style`); single PUT `<= 32 MiB`, 16 MiB multipart `> 32 MiB`, SigV4 presigned GET URLs, and `{YYYY}/{MM}/{DD}/{file.name}` key templates. |
| **Webhook (1)** | `webhook` | `envelope` (host paths stripped), `json_template`, `raw_file`, and `multipart` up to `2 GiB`; Bearer, Basic, Header, OAuth2 client-credentials (401 auto-refresh), and HMAC-SHA256 signing. |

See the full [Channels Documentation](https://t4hd3r.github.io/watchpost/channels/overview.html) for every driver's config schema and provider recipes.

---

## 60-Second Quickstart

### Option A: Single Binary

Download a prebuilt archive from [GitHub Releases](https://github.com/T4HD3R/watchpost/releases) (Linux, macOS, Windows — `amd64` & `arm64`), or build from source (Go 1.27+, Node 24+, pnpm 12+):

```bash
# Option A1: After downloading a prebuilt archive from GitHub Releases (binary named `watchpost`)
mkdir -p ./watch ./data
watchpost serve --watch-root ./watch --data-dir ./data --addr 127.0.0.1:8080

# Option A2: Or build the embedded UI + zero-CGO binary from source (Linux, macOS, Windows)
node scripts/build.mjs
./bin/watchpost serve --watch-root ./watch --data-dir ./data --addr 127.0.0.1:8080
```

Open `http://127.0.0.1:8080` to create your admin account, configure a watch folder, add a channel, and run your first rule.

### Option B: Docker Compose (Hardened Non-Root)

Official multi-arch images are published at `ghcr.io/t4hd3r/watchpost:latest` (see [deploy/docker-compose.yml](deploy/docker-compose.yml) and [deploy/Dockerfile](deploy/Dockerfile)):

```bash
cd deploy
mkdir -p watch
docker compose up -d

# Production mode always protects /setup with a one-time bootstrap token:
docker compose exec watchpost cat /data/.setup.token
```

The container runs as non-root UID/GID `10001:10001` on a read-only root filesystem with `/data` in a persistent volume and `./watch` mounted read-only at `/watch`.

---

## Push Artifacts From CI/CD (`curl`)

Create a least-privilege, rule-scoped API key (`wpk_...`) under **Settings → API Keys** with **`ingest_only: true`** and the specific target rule(s) selected in **`allowed_rule_ids`** (leaving `allowed_rule_ids` empty permits ingestion on any rule), then stream artifacts directly from GitHub Actions, GitLab CI, or cron scripts:

```bash
# Multipart upload with custom template variables and idempotency key
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Idempotency-Key: release-2026-03-15-v1" \
  -F "file=@./dist/daily-report.pdf" \
  -F 'variables={"env":"production","release":"v1.0.0"}'

# Or stream a multi-GB raw archive with O(1) client memory (--upload-file streams from disk)
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Content-Type: application/octet-stream" \
  -H "X-Filename: nightly-backup.tar.gz" \
  -H "Idempotency-Key: backup-2026-03-15" \
  --upload-file ./nightly-backup.tar.gz
```

More recipes (GitHub Actions, GitLab CI, Python, Go) are in [HTTP Streaming Ingest](https://t4hd3r.github.io/watchpost/api/streaming-ingest.html).

---

## Security Highlights

- **Filesystem Sandbox (`PathSandbox`)**: Canonicalizes every watch path, glob, and manual trigger with `EvalSymlinks` + `Abs` and re-verifies at `blob.PutFile` open time. `WATCHPOST_DATA_DIR` is unconditionally denied even when `WATCHPOST_WATCH_ROOTS="*"`.
- **Dial-Time SSRF Guard (`SSRFPolicy`)**: Validates resolved IPs inside `net.Dialer.Control` across HTTP, S3, OIDC, and SMTP, blocking loopback, RFC1918/ULA, link-local, CGNAT, and metadata ranges. Environment proxies and automatic HTTP redirects are disabled by default.
- **AES-256-GCM Secret Encryption**: Channel and OIDC secrets are encrypted at rest, excluded from frozen delivery snapshots, decrypted only at send time, and redacted from API responses, logs, and `delivery_attempts`.
- **Identity & Scoped Automation**: Production `/setup` requires `.setup.token`, OIDC enforces JWKS signature verification (`RS256`/`ES256`) and `email_verified: true` before linking local accounts, login lockout tracks real client IPs via `WATCHPOST_TRUSTED_PROXIES`, and scoped `wpk_` keys are strictly restricted to allowed ingest/run/inspect routes.

Read the full [Security Model](https://t4hd3r.github.io/watchpost/operations/security.html) or report vulnerabilities via [SECURITY.md](SECURITY.md).

---

## Key Configuration Preview

Precedence: **CLI flags > `WATCHPOST_*` environment variables > Optional YAML (`WATCHPOST_CONFIG`) > Defaults**.

| Environment Variable | Default | Purpose |
| :--- | :--- | :--- |
| `WATCHPOST_ENVIRONMENT` | `development` | Runtime mode (`development` or `production`). |
| `WATCHPOST_DATA_DIR` | `./data` | SQLite DB, CAS `blobs/`, `.master.key`, and `.setup.token`. |
| `WATCHPOST_WATCH_ROOTS` | `./watch` | Allowed watch directories (comma-separated, or `*` excluding `DataDir`). |
| `WATCHPOST_WEB_ORIGIN` | *(empty)* | Public HTTPS origin for `/d/{token}` download URLs & OIDC callbacks. |
| `WATCHPOST_TRUSTED_PROXIES` | *(empty)* | Reverse-proxy IPs/CIDRs trusted for `X-Forwarded-For` client IP extraction. |
| `WATCHPOST_MAX_BLOB_DISK_BYTES` | `10 GiB` | CAS Blob Vault disk quota enforced by declarative GC. |
| `WATCHPOST_MAX_INGEST_BYTES` | `2 GiB` | Streaming size cap for `POST /api/v1/rules/{id}/ingest`. |
| `WATCHPOST_SIGNED_DOWNLOAD_TTL` | `168h` | Default lifetime of built-in `/d/{token}` download links. |

See all **44 environment variables** and an annotated `watchpost.yaml` in the [Configuration Reference](https://t4hd3r.github.io/watchpost/operations/configuration.html).

---

## Community, Contributing & License

- **Documentation**: [https://t4hd3r.github.io/watchpost/](https://t4hd3r.github.io/watchpost/)
- **Changelog**: [CHANGELOG.md](CHANGELOG.md)
- **Contributing**: [CONTRIBUTING.md](CONTRIBUTING.md)
- **Code of Conduct**: [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)
- **Security Policy**: [SECURITY.md](SECURITY.md)
- **License**: [Apache License 2.0](LICENSE)
