---
description: "Launch Watchpost in 60 seconds using a single binary or Docker Compose, configure your first watch folder and channel, and verify end-to-end file delivery."
---

# Start locally in 30 seconds {#_60-second-quickstart}

With the binary installed, start in 30 seconds. A verified delivery also requires a configured destination.

Run `watchpost serve`, open http://127.0.0.1:8080, then run `watchpost status --json` in a second terminal. [systemd, Docker and TLS proxy](./installation).

## Step 1: Start Watchpost

Choose either the single native binary or Docker Compose.

::: code-group

```bash [Single Binary (Local Dev)]
mkdir -p ./watch ./data

# If using a prebuilt release binary from GitHub Releases (placed in PATH):
watchpost serve \
  --watch-root ./watch \
  --data-dir ./data \
  --addr 127.0.0.1:8080

# Or if building from source (`node scripts/build.mjs`), run `./bin/watchpost serve ...`
```

```bash [Docker Compose (Hardened Production)]
git clone --branch develop --single-branch https://github.com/T4HD3R/watchpost.git
cd watchpost/deploy
mkdir -p watch
docker compose up -d

# Production mode requires a one-time bootstrap token on /setup:
docker compose exec watchpost cat /data/.setup.token
```

```bash [Docker (Prebuilt GHCR Image)]
mkdir -p ./watch
docker run -d --name watchpost \
  -p 127.0.0.1:8080:8080 \
  -v watchpost_data:/data \
  -v "$(pwd)/watch:/watch:ro" \
  -e WATCHPOST_ENVIRONMENT=production \
  ghcr.io/t4hd3r/watchpost:latest

# Read the generated bootstrap token:
docker exec watchpost cat /data/.setup.token
# Note: if you bind-mount a host directory to /data instead of a named volume,
# ensure UID/GID 10001:10001 owns or can write to it first (e.g. `chown 10001:10001 ./data`).
```

:::

::: tip Production Setup Token
Whenever `WATCHPOST_ENVIRONMENT=production` (the default in `deploy/Dockerfile` and `deploy/docker-compose.yml`), Watchpost generates a one-time `wpb_...` setup token at `<DataDir>/.setup.token` (mode `0600`) until the first administrator account is created—even when accessed through a local reverse proxy. In `development` mode without `WATCHPOST_SETUP_TOKEN`, `/setup` requires no token.
:::

## Step 2: Create the Initial Administrator

1. Open `http://127.0.0.1:8080` (or your reverse-proxied URL).
2. Watchpost automatically redirects uninitialized instances to `/setup`.
3. Create your admin username and password (minimum 8 characters). If running in `production` mode, paste the token from `.setup.token`.
4. After setup succeeds, Watchpost deletes `.setup.token` and signs you in with an opaque bearer session token (`wps_...`).

::: details Prefer CLI provisioning?
You can also create the initial admin account headlessly before opening the UI:

```bash
watchpost user create \
  --username admin \
  --password 'change-me-now' \
  --email admin@example.com \
  --role admin \
  --data-dir ./data
```
:::

## Step 3: Add a Watch Source

1. Go to **Watch Sources** and click **New Watch Source**.
2. Set **Name** to `Daily Reports` and **Path** to `./watch` (or `/watch` inside Docker).
3. Keep **Recursive** enabled and **Ignore hidden** enabled.
4. Set **Include Globs** to `*.pdf, *.csv` (or leave empty to match all files).
5. Use the built-in **Live Disk Match Preview** to confirm Watchpost can see files inside the sandboxed root, then click **Save**.

## Step 4: Configure a Channel & Test Connectivity

1. Go to **Channels** and click **New Channel**.
2. Pick any of the 12 drivers—for a fast local test, try:
   - **Webhook** pointing to a webhook inspection endpoint (or a local receiver if you opt into `WATCHPOST_WEBHOOK_ALLOW_PRIVATE=true` in development),
   - **Slack / Discord / Feishu / DingTalk / Telegram** bot webhook, or
   - **SMTP / Resend / SendGrid / Mailgun** email channel.
3. Click **Test Channel** to execute a live connectivity check (for HTTP email drivers, supply a `test_recipient` to send a real verification email).

## Step 5: Create a Delivery Rule

1. Go to **Rules** and click **New Rule**.
2. Choose Trigger Kind **`file_change`** and attach your `Daily Reports` Watch Source.
3. Optionally narrow matching with **Path Pattern** (for example `reports/{YYYY}/{MM}/*.pdf` or `*.csv`).
4. Add one or more **Actions**:
   - Select your channel and a content template (Watchpost seeds 3 built-in templates: `file-delivery`, `scheduled-report`, and `im-summary-default`).
   - Add an **S3** action alongside an Email/IM action to unlock automatic [Two-Stage `Store -> Notify`](/guide/architecture#_4-two-stage-store-notify-pipeline) with presigned download links.
5. Save and enable the rule.

## Step 6: Trigger & Verify Your First Delivery

Drop a file into the watched directory:

```bash
echo "hello,watchpost" > ./watch/summary.csv
```

After the settle window expires (`WATCHPOST_WATCHER_SETTLE_SECONDS`, default `5` seconds):

1. Watchpost hashes the file, snapshots it into `./data/blobs/<sha256[:2]>/<sha256>`, and records a **File Event**.
2. A delivery row is atomically enqueued in SQLite and claimed by the worker pool.
3. Open **Deliveries** in the Web Console to inspect the rendered subject/body, attachment SHA-256, signed download link, and attempt timeline.

## What Next?

- Push artifacts directly from GitHub Actions or GitLab CI with [HTTP Streaming Ingest](/api/streaming-ingest).
- Learn how Watchpost handles stale files and date tokens in [Ingest Modes](/guide/ingest-modes).
- Harden your reverse proxy, `WATCHPOST_WEB_ORIGIN`, and `WATCHPOST_TRUSTED_PROXIES` in [Installation & Deployment](/guide/installation).
