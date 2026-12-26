<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/brand/watchpost-lockup-dark.svg" />
  <source media="(prefers-color-scheme: light)" srcset="assets/brand/watchpost-lockup-light.svg" />
  <img alt="Watchpost" src="assets/brand/watchpost-lockup-light.svg" height="60" />
</picture>

<h3>Reliable File &amp; Report Delivery in One Self-Hosted Binary</h3>

<p>
  Replace fragile cron scripts and email glue. Automatically pick up files from watch folders, schedules, or CI/CD<br/>
  and deliver them — or expiring download links — to Email, Slack, Feishu, DingTalk, Discord, Telegram, S3, and Webhooks.
</p>

<p>
  <a href="https://github.com/T4HD3R/watchpost/releases"><img src="https://img.shields.io/github/v/release/T4HD3R/watchpost?color=186066&label=Release" alt="Release" /></a>
  <a href="https://github.com/T4HD3R/watchpost/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/T4HD3R/watchpost/ci.yml?branch=main&label=CI" alt="CI Status" /></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.27+" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-186066" alt="Apache 2.0 License" /></a>
  <a href="https://t4hd3r.github.io/watchpost/"><img src="https://img.shields.io/badge/Docs-English%20%7C%20%E4%B8%AD%E6%96%87-186066" alt="Documentation" /></a>
  <a href="https://github.com/T4HD3R/watchpost/pkgs/container/watchpost"><img src="https://img.shields.io/badge/GHCR-multi--arch-186066?logo=docker&logoColor=white" alt="GHCR Image" /></a>
</p>

<p>
  <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
</p>

<p>
  <a href="https://t4hd3r.github.io/watchpost/">Documentation</a> ·
  <a href="https://t4hd3r.github.io/watchpost/guide/quickstart">Quickstart</a> ·
  <a href="https://t4hd3r.github.io/watchpost/channels/overview">12 Channels</a> ·
  <a href="https://t4hd3r.github.io/watchpost/api/streaming-ingest">CI/CD Ingest</a> ·
  <a href="https://t4hd3r.github.io/watchpost/guide/architecture">Architecture</a> ·
  <a href="https://t4hd3r.github.io/watchpost/operations/security">Security</a>
</p>

<br/>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/public/screenshots/dashboard-en-dark.webp" />
  <source media="(prefers-color-scheme: light)" srcset="docs/public/screenshots/dashboard-en-light.webp" />
  <img alt="Watchpost Built-in Web Console" src="docs/public/screenshots/dashboard-en-light.webp" width="960" />
</picture>

</div>

---

## Operator entry points (develop)

**Local:** with the matching binary installed, run `watchpost serve`, open http://127.0.0.1:8080 and run `watchpost status --json` in another terminal.

**Give an agent:** “Read the [Watchpost operations skill](skills/watchpost-ops/SKILL.md) for this revision, start the selected host on loopback, verify readiness and one controlled delivery, preview changes and report without secrets.”

[Production deployment](docs/guide/installation.md) · [Offline recovery](docs/operations/recovery.md) · [MCP client profiles](integrations/mcp) · [Acceptance and reproduction](engineering/GATEWAY-ACCEPTANCE.md)

Controlled handoff and resumable transfer:

```sh
watchpost quick-share ./report.pdf --ttl 1h --max-downloads 1 --password-env SHARE_PASSWORD
watchpost push ./release.tar --rule "$RULE_ID" --dry-run --json
watchpost skill integrate
```

## Why Watchpost?

Almost every engineering and ops team ends up nursing brittle file-shipping glue—a cron job calling `mailx`, an `inotifywait` shell loop, or a CI step piping builds to `curl`—until the day a report goes out half-written, a 400 MB archive OOM-kills the container, a restart duplicates 50 alerts, or a 30 MB PDF bounces off SMTP.

**Watchpost** replaces that entire class of fragile scripts with **one self-hosted binary** bundling a modern Web Console, embedded storage, an immutable artifact vault, and **12 delivery channels**—with zero external databases or message brokers to maintain.

| Challenge | Ad-hoc Cron / Bash Scripts | Heavy Brokers & Workflow Engines | **Watchpost** |
| :--- | :--- | :--- | :--- |
| **Deployment footprint** | Scattered scripts & crontabs | Redis + Postgres + Workers + UI | **1 binary, 0 external deps** |
| **Half-written & stale files** | Silent corruption or yesterday's report | DIY custom logic | **Write-settle wait, required-file & freshness guards** |
| **Large files (> 25 MB)** | OOM crash or SMTP hard bounce | Manual S3 presign plumbing | **Bounded streaming + automatic S3 or built-in download links** |
| **Retries after cleanup** | Source deleted/rotated mid-retry | Complex external staging | **Immutable snapshot locked on enqueue** |
| **Security & audit** | Plaintext keys in shell scripts | High ops hardening cost | **Folder sandbox, SSRF guard, encrypted secrets, full audit log** |

---

## How It Works

```mermaid
flowchart LR
    subgraph Ingest["1 · Capture"]
        W["Watch Folders<br/>Settle wait &amp; catch-up"]
        S["Scheduled Rules<br/>Timezone cron &amp; freshness check"]
        A["CI/CD HTTP Push<br/>Stream up to 2 GiB"]
    end

    subgraph Core["2 · Lock & Queue"]
        V["Artifact Vault<br/>Deduplicated immutable snapshot"]
        Q["Durable Queue<br/>Retries, backoff &amp; fallback"]
    end

    subgraph Stage1["3 · Store / Sign (Optional)"]
        S3["S3 / R2 / MinIO / B2<br/>Auto multipart + presigned URL"]
        DL["Built-in Download Vault<br/>Expiring resumable links"]
    end

    subgraph Stage2["4 · Deliver & Notify"]
        EM["Email (5)<br/>SMTP · Resend · SendGrid · Mailgun · HTTP Mail"]
        IM["Team Chat (5)<br/>Slack · Feishu · DingTalk · Discord · Telegram"]
        WH["Webhook<br/>JSON · Raw Stream · Multipart + HMAC"]
    end

    W --> V
    S --> V
    A --> V
    V --> Q
    Q --> S3
    Q --> DL
    S3 -->|"download_url injected"| Stage2
    DL -->|"download_url injected"| Stage2
```

- **Snapshot once, fan out everywhere**: Incoming files are locked into a deduplicated local vault at enqueue time. Delivering one report to 5 channels across retries stores one copy on disk—and overnight source folder cleanup never breaks retries.
- **Automatic Store &rarr; Notify**: Pair an S3 channel with Email, Chat, or Webhook in one rule and Watchpost uploads the file first, mints a presigned URL (or uses your configured `public_base_url`), and injects `download_url` into Stage 2—rendering clickable download buttons in supported Email/IM cards and exposing `download_url` in Webhook envelopes. Without S3, Watchpost's built-in resumable `/d/{token}` download vault activates automatically for Slack, Feishu, DingTalk, and oversized Email attachments (> 25 MiB), and can be opted into on any other channel (configure `WATCHPOST_WEB_ORIGIN` for full external URLs).

---

## Three Ways to Trigger Deliveries

1. **Watch Folders**: Monitor directories in real time with write-settle debouncing (no half-written files), Glob / Regex / date tokens (`{YYYY}`, `{date-1}`), live disk match preview in the console, and durable catch-up after downtime without duplicate blasts.
2. **Scheduled Collection**: Run timezone-aware cron schedules with strict freshness checks (`max_age_minutes`), missing-file alerts (`required: true`), `latest_only`, and non-destructive filename mapping.
3. **CI/CD HTTP Push (`POST /api/v1/rules/{id}/ingest`)**: Push build artifacts up to `2 GiB` with a single `curl` command using least-privilege, rule-scoped `wpk_` API keys, idempotency replay safety, dry-run mode, and runtime variables.

---

## 12 Unified Delivery Channels

| Category | Drivers | Highlights |
| :--- | :--- | :--- |
| **Email (5)** | `smtp`, `resend`, `sendgrid`, `mailgun`, `http_mail` | Visual Block / Markdown / HTML composer with version history, streaming attachments, `To`/`CC`/`BCC`/`Reply-To`, and automatic download-link fallback above `25 MiB`. |
| **Team Chat (5)** | `slack`, `feishu`, `dingtalk`, `discord`, `telegram` | Unified Format Studio with live 5-platform card preview, native download buttons, and direct streaming file uploads on Discord & Telegram. |
| **Object Storage (1)** | `s3` | AWS S3, Cloudflare R2, MinIO, Backblaze B2, and DigitalOcean Spaces; automatic multipart uploads for large files, presigned URLs, and date-templated object keys. |
| **Webhook (1)** | `webhook` | Sanitized event envelopes, custom JSON templates, raw binary files, and multipart uploads up to `2 GiB` with Bearer, Basic, OAuth2 auto-refresh, and HMAC-SHA256 signing. |

See the full [Channels Documentation](https://t4hd3r.github.io/watchpost/channels/overview) for configuration schemas and cloud recipes.

---

## 60-Second Quickstart

### Option A: Single Binary

Download a prebuilt archive from [GitHub Releases](https://github.com/T4HD3R/watchpost/releases) (Linux, macOS, Windows — `amd64` & `arm64`), or build from source (Go 1.27+, Node 24+, pnpm 12+):

```bash
# Option A1: Run the prebuilt binary from GitHub Releases
mkdir -p ./watch ./data
watchpost serve --watch-root ./watch --data-dir ./data --addr 127.0.0.1:8080

# Option A2: Build the embedded Web UI + static binary from source
node scripts/build.mjs
./bin/watchpost serve --watch-root ./watch --data-dir ./data --addr 127.0.0.1:8080
```

Open `http://127.0.0.1:8080` to create your admin account, connect a channel, and launch your first delivery rule.

### Option B: Docker Compose (Hardened Non-Root)

Official multi-arch images are published at `ghcr.io/t4hd3r/watchpost:latest` (see [deploy/docker-compose.yml](deploy/docker-compose.yml) and [deploy/Dockerfile](deploy/Dockerfile)):

```bash
cd deploy
mkdir -p watch
docker compose up -d

# Production mode protects /setup with a one-time bootstrap token:
docker compose exec watchpost cat /data/.setup.token
```

The container runs as non-root UID/GID `10001:10001` on a read-only root filesystem with `/data` in a persistent volume and `./watch` mounted read-only.

---

## Push Artifacts From CI/CD (`curl`)

Create a least-privilege, rule-scoped API key (`wpk_...`) under **Settings → API Keys** (`ingest_only: true` with your target rule selected), then stream artifacts straight from GitHub Actions, GitLab CI, or cron scripts:

```bash
# Multipart upload with custom variables and idempotency key
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Idempotency-Key: release-2026-12-19-v1" \
  -F "file=@./dist/daily-report.pdf" \
  -F 'variables={"env":"production","release":"v1.0.0"}'

# Stream a multi-GB raw archive straight from disk
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Content-Type: application/octet-stream" \
  -H "X-Filename: nightly-backup.tar.gz" \
  -H "Idempotency-Key: backup-2026-12-19" \
  --upload-file ./nightly-backup.tar.gz
```

More recipes (GitHub Actions, GitLab CI, Python, Go) are in [HTTP Streaming Ingest](https://t4hd3r.github.io/watchpost/api/streaming-ingest).

---

## Security & Production Hardening

- **Strict Folder Sandbox**: Watchpost only reads files inside approved watch roots (`WATCHPOST_WATCH_ROOTS`) after symlink canonicalization, and unconditionally blocks access to its own `WATCHPOST_DATA_DIR`.
- **Dial-Time SSRF Guard**: Blocks loopback, private RFC1918/ULA, link-local, and cloud metadata IPs at connection time across HTTP, S3, OIDC, and SMTP, with redirects and env proxies disabled by default.
- **Encrypted Credentials at Rest**: Channel and OIDC secrets are encrypted with AES-256-GCM, masked in API responses, decrypted only at send time, and never written to logs or delivery attempts.
- **Enterprise-Ready Auth**: One-time setup token in production, JWKS-verified OIDC SSO (`email_verified: true`), real-IP login lockout behind reverse proxies, and scoped `wpk_` automation keys.

Read the full [Security Model](https://t4hd3r.github.io/watchpost/operations/security) or report vulnerabilities via [SECURITY.md](SECURITY.md).

---

## Key Configuration Preview

Precedence: **CLI flags > `WATCHPOST_*` environment variables > Optional YAML (`WATCHPOST_CONFIG`) > Defaults**.

| Environment Variable | Default | Purpose |
| :--- | :--- | :--- |
| `WATCHPOST_ENVIRONMENT` | `development` | Runtime mode (`development` or `production`). |
| `WATCHPOST_DATA_DIR` | `./data` | Embedded database, artifact vault, `.master.key`, and `.setup.token`. |
| `WATCHPOST_WATCH_ROOTS` | `./watch` | Allowed watch directories (comma-separated, or `*` excluding `DataDir`). |
| `WATCHPOST_WEB_ORIGIN` | *(empty)* | Public HTTPS origin for `/d/{token}` download URLs & OIDC callbacks. |
| `WATCHPOST_TRUSTED_PROXIES` | *(empty)* | Reverse-proxy IPs/CIDRs trusted for client IP detection. |
| `WATCHPOST_MAX_BLOB_DISK_BYTES` | `10 GiB` | Disk quota for Watchpost's artifact vault. |
| `WATCHPOST_MAX_INGEST_BYTES` | `2 GiB` | Max streaming upload size for HTTP ingest. |
| `WATCHPOST_SIGNED_DOWNLOAD_TTL` | `168h` | Default lifetime of built-in download links. |

See all **server configuration options** and an annotated `watchpost.yaml` in the [Configuration Reference](https://t4hd3r.github.io/watchpost/operations/configuration).

---

## Documentation, Contributing & License

- **Documentation (EN / 中文)**: [https://t4hd3r.github.io/watchpost/](https://t4hd3r.github.io/watchpost/) · [简体中文文档](https://t4hd3r.github.io/watchpost/zh/)
- **Changelog**: [CHANGELOG.md](CHANGELOG.md)
- **Contributing**: [CONTRIBUTING.md](CONTRIBUTING.md)
- **Code of Conduct**: [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)
- **Security Policy**: [SECURITY.md](SECURITY.md)
- **License**: [Apache License 2.0](LICENSE)
