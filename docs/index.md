---
layout: home
title: Watchpost — File & Artifact Delivery Gateway
titleTemplate: false
description: Single-binary, zero-dependency, self-hosted File & Artifact Delivery Gateway with O(1) streaming, CAS Blob Vault, and 12 channel drivers.

hero:
  name: Watchpost
  text: Reliable File & Artifact Delivery in One Binary
  tagline: Ingest from watch folders, cron schedules, or HTTP streams. Lock immutable CAS snapshots at enqueue time, stream with O(1) memory, and deliver files plus signed download links to people and systems.
  image:
    light: /brand/watchpost-mark.svg
    dark: /brand/watchpost-mark-dark.svg
    alt: Watchpost
  actions:
    - theme: brand
      text: Get Started
      link: /guide/what-is-watchpost
    - theme: alt
      text: 60-Second Quickstart
      link: /guide/quickstart
    - theme: alt
      text: API Reference
      link: /api/reference

features:
  - icon: 📦
    title: Single Binary, Zero CGO
    details: Pure Go (CGO_ENABLED=0) with an embedded React console and WAL-mode SQLite. No Redis, RabbitMQ, Postgres, or external object store required.
  - icon: 🌊
    title: O(1) Streaming Architecture
    details: Streams multi-gigabyte artifacts from disk into CAS and outbound channels with <= 16 MiB RAM per worker — no os.ReadFile buffering or OOM spikes.
  - icon: 🔒
    title: Enqueue-Time CAS Snapshots
    details: Deduplicates artifacts by SHA-256 into DataDir/blobs/ at enqueue time with declarative pin-based GC, so source rotations never corrupt retries.
  - icon: 🔗
    title: Two-Stage Store → Notify
    details: Automatically uploads to S3 (multipart > 32 MiB) or mints built-in /d/{token} signed download links with HTTP Range resume before releasing notifications.
  - icon: 🛡️
    title: Hardened Security Boundaries
    details: Symlink-resolved PathSandbox, dial-time SSRF protection, AES-256-GCM secret encryption, JWKS-verified OIDC, and rule-scoped wpk_ ingest API keys.
  - icon: 📡
    title: 12 Streaming Channel Drivers
    details: One unified gateway for Email (5 drivers), Instant Messaging (5 drivers), S3-compatible Object Storage, and HMAC-signed Webhooks.
---

<div class="wp-home-section">
  <div class="wp-stats-strip">
    <div class="wp-stat-card">
      <div class="wp-stat-value">&le; 16 MiB</div>
      <div class="wp-stat-label">O(1) streaming worker memory ceiling for multi-GB artifacts</div>
    </div>
    <div class="wp-stat-card">
      <div class="wp-stat-value">12 Drivers</div>
      <div class="wp-stat-label">Email, Slack, Feishu, DingTalk, Discord, Telegram, S3 &amp; Webhooks</div>
    </div>
    <div class="wp-stat-card">
      <div class="wp-stat-value">3 Ingest Modes</div>
      <div class="wp-stat-label">Watch Folders, Timezone Cron Collection &amp; HTTP Streaming Push</div>
    </div>
    <div class="wp-stat-card">
      <div class="wp-stat-value">0 External Deps</div>
      <div class="wp-stat-label">Single static binary with embedded Web UI &amp; WAL SQLite</div>
    </div>
  </div>
</div>

<div class="wp-home-section">
  <div class="wp-section-eyebrow">Quickstart</div>
  <h2 class="wp-section-title">Up and delivering in 60 seconds</h2>
  <p class="wp-section-lead">
    Run the published multi-arch container image or a single native binary. Watchpost boots its HTTP API, embedded console, directory watcher, cron scheduler, and delivery workers in one process.
  </p>

::: code-group

```bash [Docker (GHCR)]
mkdir -p ./watch
docker run -d --name watchpost \
  -p 8080:8080 \
  -v watchpost_data:/data \
  -v "$(pwd)/watch:/watch:ro" \
  -e WATCHPOST_ENVIRONMENT=production \
  -e WATCHPOST_WEB_ORIGIN=https://watchpost.example.com \
  ghcr.io/t4hd3r/watchpost:latest

# Read the one-time production bootstrap token for /setup
docker exec watchpost cat /data/.setup.token
```

```bash [Single Binary]
# Download from GitHub Releases, or build from source with `node scripts/build.mjs`
mkdir -p ./watch ./data
watchpost serve \
  --watch-root ./watch \
  --data-dir ./data \
  --addr 127.0.0.1:8080
```

```bash [CI/CD HTTP Ingest]
curl -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Idempotency-Key: release-2026-01-15-v1" \
  -F "file=@./dist/daily-report.pdf" \
  -F 'variables={"env":"production","release":"v1.0.0"}'
```

:::

</div>

<div class="wp-home-section">
  <div class="wp-section-eyebrow">Architecture</div>
  <h2 class="wp-section-title">Snapshot once. Fan out everywhere.</h2>
  <p class="wp-section-lead">
    Whether an artifact lands in a monitored folder, gets collected on a cron schedule, or streams in from CI/CD, Watchpost locks an immutable SHA-256 blob before queuing atomic SQLite deliveries and optional Stage 1 &rarr; Stage 2 signed download injection.
  </p>

```mermaid
flowchart LR
    subgraph Ingest["3 Ingest Modes"]
        W["Watch Folders<br/>fsnotify + SQLite watermark"]
        S["Scheduled Collection<br/>Timezone cron + freshness"]
        A["HTTP Streaming Ingest<br/>POST /api/v1/rules/{id}/ingest"]
    end

    subgraph Core["Durable Core"]
        CAS["CAS Blob Vault<br/>&lt;DataDir&gt;/blobs/ + Pin GC"]
        Q["SQLite WAL Queue<br/>Atomic leases &amp; retries"]
    end

    subgraph Stage1["Stage 1 · Store & Sign"]
        S3["S3-Compatible Storage<br/>Multipart &gt; 32 MiB + SigV4"]
        DL["Built-in Download Vault<br/>GET /d/{token} · Range"]
    end

    subgraph Stage2["Stage 2 · Notify"]
        EM["Email (5)<br/>SMTP · SendGrid · Resend<br/>Mailgun · HTTP Mail"]
        IM["Instant Messaging (5)<br/>Slack · Feishu · DingTalk<br/>Discord · Telegram"]
        WH["Webhook<br/>Envelope · JSON · Raw<br/>Multipart + HMAC"]
    end

    W --> CAS
    S --> CAS
    A --> CAS
    CAS --> Q
    Q --> S3
    Q --> DL
    S3 -->|"download_url"| Stage2
    DL -->|"download_url"| Stage2
```

</div>

<div class="wp-home-section">
  <div class="wp-section-eyebrow">Ecosystem</div>
  <h2 class="wp-section-title">12 unified streaming channel drivers</h2>
  <p class="wp-section-lead">
    Every destination shares the same encrypted credential store, sliding-window rate limiter, fallback channel routing, live connectivity testing, and delivery attempt audit trail.
  </p>

  <div class="wp-driver-grid">
    <div class="wp-driver-card">
      <h3>Email (5 Drivers)</h3>
      <p>Streaming MIME, Base64, and multipart attachments with visual Block/Markdown/HTML templates and automatic signed-link fallback above 25 MiB.</p>
      <div class="wp-pill-row">
        <span class="wp-pill">smtp</span>
        <span class="wp-pill">sendgrid</span>
        <span class="wp-pill">resend</span>
        <span class="wp-pill">mailgun</span>
        <span class="wp-pill">http_mail</span>
      </div>
    </div>
    <div class="wp-driver-card">
      <h3>Instant Messaging (5 Drivers)</h3>
      <p>Native cards with download buttons, 5-platform live Format Studio preview, and streaming uploads on Discord and Telegram (atomic media groups).</p>
      <div class="wp-pill-row">
        <span class="wp-pill">slack</span>
        <span class="wp-pill">feishu</span>
        <span class="wp-pill">dingtalk</span>
        <span class="wp-pill">discord</span>
        <span class="wp-pill">telegram</span>
      </div>
    </div>
    <div class="wp-driver-card">
      <h3>Object Storage (1 Driver)</h3>
      <p>Pure-Go SigV4 for AWS S3, Cloudflare R2, MinIO, and Backblaze B2. Single PUT &le; 32 MiB, 16 MiB multipart &gt; 32 MiB, and presigned GET URLs.</p>
      <div class="wp-pill-row">
        <span class="wp-pill">s3</span>
        <span class="wp-pill">SigV4</span>
        <span class="wp-pill">Multipart</span>
      </div>
    </div>
    <div class="wp-driver-card">
      <h3>Webhook (1 Driver)</h3>
      <p>Envelope (host paths stripped), custom JSON templates, raw binary files, and multipart streams up to 2 GiB with Bearer, Basic, OAuth2, or HMAC-SHA256.</p>
      <div class="wp-pill-row">
        <span class="wp-pill">webhook</span>
        <span class="wp-pill">HMAC-SHA256</span>
        <span class="wp-pill">OAuth2</span>
      </div>
    </div>
  </div>
</div>
