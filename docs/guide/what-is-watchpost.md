---
description: "Learn what Watchpost is, which operational file delivery problems it replaces, and how it delivers reports, backups, and CI/CD artifacts reliably in one self-hosted binary."
---

# What is Watchpost?

**Watchpost** is a self-hosted **File & Artifact Delivery Gateway** packaged as a single lightweight binary with a built-in Web Console.

It replaces the fragile file-shipping glue every engineering and ops team ends up maintaining—cron jobs calling `mailx`, `inotifywait` shell loops, ad-hoc Python emailers, and brittle `curl` upload scripts that send half-written reports, crash on large archives, duplicate alerts after restarts, or scatter credentials across servers.

## Problems Watchpost Solves

Most teams generate critical files outside their core application stack and need to get them to people or systems on time:

- **Nightly finance, sales, or BI reports**: Watch an export folder or collect on a weekday schedule, verify the file is fresh, email stakeholders with a clean branded template, and drop a summary card into Slack or Feishu.
- **CI/CD build artifacts, mobile binaries, and SBOMs**: Push archives straight from GitHub Actions or GitLab CI with a single `curl` command, store them in S3 or Cloudflare R2, and announce release links in Discord, Telegram, Slack, or DingTalk.
- **Compliance & audit deliverables**: Require that today's report actually exists and isn't stale—failing loudly with an alert instead of quietly emailing yesterday's file or an empty message.
- **Large diagnostic bundles & database backups**: Automatically switch files that exceed the 25 MB email attachment limit into time-limited, resumable download links—either via your own S3 bucket or Watchpost's built-in download vault.

## How Watchpost Works

1. **Capture reliably**: Discover files via real-time **Watch Folders** (with write-settle debouncing and downtime catch-up), **Scheduled Collection** (timezone-aware cron with freshness checks), or **HTTP Streaming Ingest** from CI/CD and scripts.
2. **Lock an immutable snapshot**: The moment a file is queued, Watchpost stores a deduplicated copy in its built-in vault. Even if the source folder is rotated or cleaned up a second later, multi-channel fan-out and retries complete safely.
3. **Store, sign, and notify**: Combine an S3 storage action with Email, Chat, or Webhook actions in one rule. Watchpost completes the upload and generates a presigned URL (or `public_base_url`) first, then releases Stage 2 with `download_url` injected (rendered as download buttons in supported Email/IM templates and exposed in Webhook envelopes). Without S3, the built-in `/d/{token}` download vault activates automatically for Slack, Feishu, DingTalk, and oversized emails (> 25 MiB), and can be opted into on any other channel action (set `WATCHPOST_WEB_ORIGIN` for full external URLs).

## Why Teams Choose Watchpost

| Capability | What it means in day-to-day operations |
| :--- | :--- |
| **Zero-dependency deployment** | Run one static binary or Docker container—no Redis, PostgreSQL, RabbitMQ, or external storage cluster required. |
| **Built-in visual console** | Create rules, test live glob matches on disk, preview chat cards across 5 IM platforms simultaneously, and inspect every delivery attempt. |
| **Effortless large-file delivery** | End-to-end streaming keeps memory flat (under 16 MiB per worker), handling multi-GB artifacts on small VMs without OOM kills. |
| **Automatic large-attachment fallback** | Files above 25 MB seamlessly degrade from email attachments into expiring, HTTP-Range resumable download links. |
| **Production security by default** | Strict folder sandboxing, dial-time SSRF protection, encrypted credentials at rest, OIDC SSO support, and least-privilege CI/CD ingest keys. |
| **Resilient retries & fallbacks** | Exponential backoff retries, automatic failover to a backup channel (e.g., Resend &rarr; SMTP), and auto-pause protection on broken rules. |

::: tip Looking for engineering internals?
If you want the exact architectural invariants (`CGO_ENABLED=0`, WAL SQLite pools, `O(1)` streaming pipes, SHA-256 CAS vault with declarative pin-based GC, `PathSandbox`, and `SSRFPolicy`), dive into [Architecture & Data Flow](/guide/architecture) and [Security Model](/operations/security).
:::

## When to Use Watchpost

| Use Case | Fit | Why |
| :--- | :--- | :--- |
| Automated delivery of reports, exports, backups, and CI builds | **Ideal** | Purpose-built for file discovery, freshness checks, immutable snapshots, signed download links, and 12 outbound channels. |
| Replacing `cron` + `mailx` / `curl` / Python shipping scripts | **Ideal** | Adds settle debouncing, retries, fallback channels, audit logs, Prometheus metrics, and a live Web UI in one binary. |
| Sharing >25 MB files via Email, Slack, Feishu, or DingTalk | **Ideal** | Automatically hosts files on S3/R2 or the built-in download vault and injects expiring download buttons. |
| High-throughput event streaming (100k+ tiny JSON msgs/sec) | **Not intended** | Use Kafka, NATS, or Redpanda for sub-millisecond message brokering; Watchpost is optimized for durable file & artifact delivery. |
| General-purpose ETL or multi-step DAG compute | **Not intended** | Use Airflow, Temporal, or Dagster for data transformation, then hand the finished output to Watchpost for delivery. |

## Next Steps

- Ready to try it? Follow the [60-Second Quickstart](/guide/quickstart).
- Deploying to a server? Read [Installation & Deployment](/guide/installation).
- Exploring integrations? Browse all [12 Channel Drivers](/channels/overview).
