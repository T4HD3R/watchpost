---
layout: home
title: Watchpost — Self-Hosted File & Artifact Delivery Gateway
titleTemplate: false
description: "Automate file, report, backup, and CI/CD artifact delivery in one self-hosted binary. Watch folders, run scheduled collections, or push via HTTP and deliver to Email, Slack, Feishu, DingTalk, Discord, Telegram, S3, and Webhooks."

hero:
  name: Watchpost
  text: Reliable file & report delivery, in one binary.
  tagline: Replace brittle cron scripts and email glue. Automatically pick up files from folders, schedules, or CI/CD and deliver them — or expiring download links — to Email, Slack, Feishu, DingTalk, Discord, Telegram, S3, and Webhooks.
  actions:
    - theme: brand
      text: Get Started
      link: /guide/what-is-watchpost
    - theme: alt
      text: 60-Second Quickstart
      link: /guide/quickstart
    - theme: alt
      text: Explore Channels
      link: /channels/overview
---

<div class="wp-home-section wp-home-section-tight">
  <div class="wp-stats-strip">
    <div class="wp-stat-card">
      <div class="wp-stat-value">60 Seconds</div>
      <div class="wp-stat-label">Single static binary with built-in Web Console — zero external databases or brokers</div>
    </div>
    <div class="wp-stat-card">
      <div class="wp-stat-value">12 Channels</div>
      <div class="wp-stat-label">Email, Slack, Feishu, DingTalk, Discord, Telegram, S3 storage &amp; Webhooks</div>
    </div>
    <div class="wp-stat-card">
      <div class="wp-stat-value">3 Ways In</div>
      <div class="wp-stat-label">Watch folders, timezone-aware schedules, or one-line CI/CD HTTP uploads</div>
    </div>
    <div class="wp-stat-card">
      <div class="wp-stat-value">Streaming I/O</div>
      <div class="wp-stat-label">Streams gigabyte-scale archives without memory spikes or OOM crashes</div>
    </div>
  </div>
</div>

<ScenarioWorkbench />

<div class="wp-home-section">
  <div class="wp-section-eyebrow">Built-in Console</div>
  <h2 class="wp-section-title">A real control plane — not another headless config file</h2>
  <p class="wp-section-lead">
    Configure rules, preview disk file matches, design rich cards for 5 chat platforms at once, test channel credentials live, and audit every delivery attempt straight from the embedded Web UI.
  </p>
  <ConsoleShowcase />
</div>

<div class="wp-home-section">
  <div class="wp-section-eyebrow">Why Watchpost</div>
  <h2 class="wp-section-title">Everything fragile glue scripts get wrong, solved out of the box</h2>
  <p class="wp-section-lead">
    Teams spend years patching cron jobs, <code>mailx</code> scripts, and ad-hoc S3 uploaders. Watchpost replaces that entire mess with one observable, production-hardened gateway.
  </p>

  <div class="wp-compare-grid">
    <div class="wp-compare-card wp-compare-card-before">
      <span class="wp-compare-badge">Before · Ad-hoc Scripts</span>
      <h3>Fragile cron &amp; shell glue</h3>
      <ul class="wp-compare-list">
        <li>Files sent half-written while an export job is still flushing to disk</li>
        <li>Yesterday's stale report emailed silently with no freshness check</li>
        <li>30 MB PDFs and build archives bounce off SMTP size caps</li>
        <li>Large uploads spike memory and OOM-kill containers overnight</li>
        <li>API keys and webhooks scattered across crontabs and shell history</li>
      </ul>
    </div>
    <div class="wp-compare-card wp-compare-card-after">
      <span class="wp-compare-badge">After · Watchpost</span>
      <h3>Predictable, auditable delivery</h3>
      <ul class="wp-compare-list">
        <li>Waits for files to finish writing, verifies freshness, and fails loudly if missing</li>
        <li>Locks an immutable snapshot on enqueue so source cleanup never breaks retries</li>
        <li>Automatically converts oversized files into expiring S3 or built-in download links</li>
        <li>Streams multi-GB files directly from disk with flat, predictable memory</li>
        <li>Encrypted credentials, folder sandboxing, SSRF guards, and full audit history</li>
      </ul>
    </div>
  </div>

  <ProductFeatures />
</div>

<div class="wp-home-section">
  <div class="wp-section-eyebrow">Integrations</div>
  <h2 class="wp-section-title">Deliver once to people, teams, buckets, and downstream APIs</h2>
  <p class="wp-section-lead">
    Combine storage and notifications in a single rule: upload an archive to S3 or Cloudflare R2 first, then automatically inject <code>download_url</code> into Email cards, Slack/Feishu/DingTalk/Discord/Telegram messages, or Webhook envelopes (with built-in <code>/d/{token}</code> links available when S3 isn't used).
  </p>
  <IntegrationEcosystem />
</div>

<div class="wp-home-section">
  <div class="wp-section-eyebrow">Quickstart</div>
  <h2 class="wp-section-title">Up and delivering in 60 seconds</h2>
  <p class="wp-section-lead">
    Launch Watchpost with Docker or a single prebuilt binary. The Web Console, directory watcher, scheduler, download vault, and delivery workers start together in one lightweight process.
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

# Print the one-time setup token for /setup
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

```bash [CI/CD Push (curl)]
curl -X POST "https://watchpost.example.com/api/v1/rules/<rule_id>/ingest" \
  -H "Authorization: Bearer wpk_your_scoped_key" \
  -H "Idempotency-Key: release-2026-12-19-v1" \
  -F "file=@./dist/daily-report.pdf" \
  -F 'variables={"env":"production","release":"v1.0.0"}'
```

:::

</div>

<div class="wp-home-section">
  <div class="wp-section-eyebrow">How It Works</div>
  <h2 class="wp-section-title">Capture once. Store or sign. Fan out everywhere.</h2>
  <p class="wp-section-lead">
    Every incoming file is snapshotted once in Watchpost's built-in vault, queued reliably with automatic retries, and routed through optional Stage 1 storage before Stage 2 alerts fire. Want the engineering internals? Read the <a href="./guide/architecture">Architecture &amp; Data Flow</a> deep dive.
  </p>

```mermaid
flowchart LR
    subgraph Ingest["1 · Capture"]
        W["Watch Folders<br/>Settle debounce &amp; catch-up"]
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
        EM["Email (5)<br/>SMTP · Resend · SendGrid<br/>Mailgun · HTTP Mail"]
        IM["Team Chat (5)<br/>Slack · Feishu · DingTalk<br/>Discord · Telegram"]
        WH["Webhook<br/>JSON · Raw Stream<br/>Multipart + HMAC"]
    end

    W --> V
    S --> V
    A --> V
    V --> Q
    Q --> S3
    Q --> DL
    S3 -->|"download_url"| Stage2
    DL -->|"download_url"| Stage2
```

  <div class="wp-cta-banner">
    <div class="wp-cta-copy">
      <h2>Ready to retire your brittle delivery scripts?</h2>
      <p>Run Watchpost locally or in Docker in under a minute — Apache-2.0 licensed, self-hosted, and built for reliable operations.</p>
    </div>
    <div class="wp-cta-actions">
      <a class="wp-cta-btn wp-cta-btn-brand" href="./guide/quickstart">Start in 60 Seconds</a>
      <a class="wp-cta-btn wp-cta-btn-alt" href="https://github.com/T4HD3R/watchpost" target="_blank" rel="noreferrer">View on GitHub</a>
    </div>
  </div>
</div>
