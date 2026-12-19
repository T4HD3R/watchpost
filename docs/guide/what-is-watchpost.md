# What is Watchpost?

**Watchpost** is a single-binary, zero-dependency, self-hosted **File & Artifact Delivery Gateway** built in Go (`CGO_ENABLED=0`) with an embedded React console and pure-Go SQLite (`WAL`).

It exists to replace fragile, unmonitored file-shipping glue scripts—the cron jobs, `inotifywait` loops, ad-hoc Python emailers, and brittle `curl` wrappers that quietly fail when a file is still being written, crash with OOM on a 400 MiB report, duplicate alerts on restart, or leak credentials into shell history.

## The Problem Watchpost Solves

Most teams have critical operational artifacts generated outside their main application stack:

- **Nightly financial or BI exports** written to a shared directory that must be renamed, validated for freshness, emailed to stakeholders, and posted to Slack or Feishu.
- **CI/CD build artifacts, SBOMs, or test bundles** that need to land in S3/R2 and trigger signed-link notifications in Discord, Telegram, DingTalk, or downstream webhooks.
- **Scheduled compliance reports** where sending *yesterday's* stale file—or silently sending an email with zero attachments—is worse than failing loudly.
- **Large diagnostic archives** that exceed the 25 MiB email provider cap and need an automatic, time-bounded download link instead of a hard bounce.

Building this reliably with shell scripts or general-purpose workflow engines quickly turns into an operational tax: you end up maintaining retry queues, deduplication state, file-write settle timers, secret encryption, SSRF defenses, and audit trails by hand.

Watchpost packages the entire artifact delivery pipeline into **one static binary** with a clean Web Console and typed HTTP API.

## Core Architectural Invariants

Every subsystem in Watchpost is engineered around six strict guarantees:

1. **Zero-Dependency Single Binary**: Pure-Go SQLite (`modernc.org/sqlite`) with separate writer (`MaxOpenConns(1)`) and concurrent reader pools in `WAL` mode, plus the React Web Console embedded directly into the executable.
2. **`O(1)` Streaming Memory (`<= 16 MiB` per worker)**: Artifacts are streamed from disk via `*os.File`, `io.SectionReader`, and `io.Pipe` using 64 KiB copy buffers. Watchpost never loads user files into memory with `os.ReadFile` or `bytes.Buffer`.
3. **Enqueue-Time CAS Snapshots & Declarative GC**: The moment a file matches a rule or arrives via HTTP ingest, it is streamed into `<DataDir>/blobs/<sha256[:2]>/<sha256>`. Fanning one artifact out to 5 channels and retrying 5 times stores **1 physical blob**, and rotating or deleting the source file never corrupts in-flight retries.
4. **Two-Stage `Store -> Notify` Pipelines**: When a rule combines an `s3` storage action with Email, IM, or Webhook notifications, Watchpost executes Stage 1 (S3 upload + SigV4 presigned GET URL generation) first, then atomically releases Stage 2 notifications with `download_url` injected. Without S3, Watchpost mints built-in `/d/{token}` signed download links with HTTP Range resume.
5. **Defense-in-Depth Security Boundaries**: Symlink-resolved `PathSandbox` (always denying `DataDir` even when `WATCHPOST_WATCH_ROOTS="*"`), dial-time `SSRFPolicy` across HTTP/S3/OIDC/SMTP, AES-256-GCM credential encryption at rest, JWKS-verified OIDC, and rule-scoped `wpk_` ingest API keys.
6. **Atomic SQLite Queue & Crash Recovery**: Claiming, heartbeating, retrying, canceling, and reaping expired leases execute as single atomic SQL transitions with state guards. Persistent `watch_file_states` watermarks survive multi-day downtime without missed files or duplicate blasts on restart.

## When to Use Watchpost

| Use Case | Watchpost Fit | Why |
| :--- | :--- | :--- |
| Automated delivery of reports, backups, exports, and CI artifacts | **Ideal** | Purpose-built for file discovery, freshness checks, CAS snapshots, signed downloads, and 12 outbound channels. |
| Replacing brittle `cron` + `mailx` / `curl` / Python shipping scripts | **Ideal** | Adds settle debouncing, retries, fallback channels, audit logs, Prometheus metrics, and a live UI in one binary. |
| Shipping >25 MiB files over Email & IM | **Ideal** | Automatic fallback from binary attachments to S3 presigned URLs or built-in `/d/{token}` Range-resumable links. |
| High-throughput event streaming (100k+ JSON msgs/sec) | **Not intended** | Use Kafka, NATS, or Redpanda for sub-millisecond message brokering; Watchpost is optimized for durable artifact delivery. |
| General-purpose ETL or multi-step DAG compute | **Not intended** | Use Airflow, Temporal, or Dagster for data transformation, then push the final output to Watchpost for delivery. |

## Next Steps

- Ready to launch? Follow the [60-Second Quickstart](/guide/quickstart).
- Deploying to production? Read [Installation & Deployment](/guide/installation).
- Want to see how every piece fits together? Explore [Architecture & Data Flow](/guide/architecture).
