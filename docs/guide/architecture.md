---
description: "Deep dive into Watchpost's engineering architecture: pure-Go WAL SQLite split pools, enqueue-time SHA-256 CAS vault, atomic queue leases, two-stage Store-to-Notify pipelines, and O(1) streaming."
---

# Architecture & Data Flow

Watchpost runs all subsystems—HTTP API, embedded Web Console, directory watcher, cron scheduler, delivery worker pool, and background maintenance—inside a single Go process backed by one SQLite database and an on-disk Content-Addressable Storage (CAS) Blob Vault.

## End-to-End Pipeline

```mermaid
flowchart TB
    subgraph Ingest["1. Ingest Sources"]
        WS["Watch Folders<br/>fsnotify + Settle Debounce + Watermarks"]
        CR["Cron Scheduler<br/>5-field TZ Cron + Freshness Checks"]
        API["HTTP Streaming Ingest<br/>POST /api/v1/rules/{id}/ingest"]
    end

    subgraph Plan["2. Enqueue & Snapshot (O(1) RAM)"]
        SB["PathSandbox.Resolve<br/>EvalSymlinks + Abs + DataDir Deny"]
        CAS["CAS Blob Vault<br/>&lt;DataDir&gt;/blobs/&lt;sha[:2]&gt;/&lt;sha&gt; (0600)"]
        PL["Queue Planner<br/>Freeze DeliveryPlan · Partition Stages<br/>Mint /d/{token} · Pin delivery_blobs"]
    end

    subgraph Queue["3. SQLite WAL Durable Queue"]
        DB["deliveries · delivery_blobs<br/>signed_downloads · delivery_attempts"]
        WRK["Worker Pool<br/>Atomic Claim · Lease Heartbeat · Backoff"]
    end

    subgraph Dispatch["4. Two-Stage Outbound Delivery (SSRFPolicy)"]
        S1["Stage 1: Storage (S3)<br/>Single PUT &le; 32 MiB · Multipart &gt; 32 MiB<br/>SigV4 Presigned GET URL"]
        S2["Stage 2: Notifications<br/>Email (5) · IM (5) · Webhook (1)<br/>download_url auto-injected"]
    end

    WS --> SB
    CR --> SB
    SB --> CAS
    API -->|"PutReader (64 KiB buf)"| CAS
    CAS --> PL
    PL --> DB
    DB --> WRK
    WRK --> S1
    S1 -->|"Atomic release of staged dependents"| WRK
    WRK --> S2
```

## Subsystems

### 1. Pure-Go SQLite (`WAL`) with Split Pools

Watchpost uses `modernc.org/sqlite` (`CGO_ENABLED=0`) with two physically separated connection pools (`internal/store/db.go`):

- **Writer pool**: `MaxOpenConns(1)` — serializes writes cleanly inside the Go process to avoid `SQLITE_BUSY` lock storms.
- **Reader pool**: `MaxOpenConns(WATCHPOST_SQLITE_READ_CONNS)` (default `4`, `mode=ro`) — serves concurrent UI queries, metrics, and download token lookups without blocking writers.
- **Mandatory PRAGMAs**: `journal_mode(WAL)`, `busy_timeout(15000)`, `foreign_keys(1)`, `synchronous(NORMAL)`, and `temp_store(MEMORY)`.
- **Schema migrations**: Embedded via `goose/v3` and applied automatically on startup. All timestamps are stored in UTC `RFC3339Nano` via an injected `Clock`.

### 2. Enqueue-Time CAS Blob Vault

Instead of keeping live references to files in watched directories—which might be rotated, truncated, or deleted before a retry runs—Watchpost streams every matched or uploaded artifact into `<DataDir>/blobs/<sha256[:2]>/<sha256>` (`0600`) **at enqueue time**:

1. Content is streamed through a 64 KiB buffer into `<DataDir>/blobs/tmp/tmp_*` while computing its SHA-256 digest simultaneously (`io.MultiWriter`).
2. On completion, the file is atomically renamed into its content-addressed shard path. If an identical SHA-256 blob already exists on disk, the temporary file is discarded—giving instant deduplication.
3. Fanning one artifact out to 5 channels and retrying 5 times stores **1 physical file** on disk.
4. For local filesystem reads (`blob.PutFile`), `PathSandbox.Resolve` is re-run right before `os.Open` to defeat symlink TOCTOU races.

### 3. Atomic Queue State Machine & Worker Leases

Every delivery row moves through an explicit state machine:

```mermaid
stateDiagram-v2
    [*] --> staged : Stage 2 waiting on Stage 1 S3
    [*] --> pending : Ready immediately
    staged --> pending : Stage 1 succeeded (links injected)
    staged --> failed : Stage 1 failed terminally (ERR_STAGE_DEPENDENCY_FAILED)
    staged --> canceled : Stage 1 canceled (ERR_STAGE_DEPENDENCY_FAILED)
    pending --> running : Atomic ClaimNextBatch (lease acquired)
    running --> succeeded : Driver succeeded (CompleteDelivery)
    running --> pending : Retryable error &lt; MaxAttempts (ScheduleRetry)
    running --> pending : Lease expired (ReapExpiredLeases)
    running --> failed : Permanent error or MaxAttempts exhausted
    pending --> canceled : Operator cancel or rule auto-pause
    failed --> pending : Operator manual retry
    canceled --> pending : Operator manual retry
```

Key reliability mechanics:

- **Lease & Heartbeat**: Workers claim up to `WATCHPOST_QUEUE_BATCH_SIZE` (default `16`) due deliveries with a lease of `WATCHPOST_QUEUE_LEASE_DURATION` (default `120s`) and renew every `WATCHPOST_QUEUE_HEARTBEAT_INTERVAL` (default `20s`). If renewal fails, the worker cancels the execution context to prevent duplicate sends.
- **Crash recovery**: On startup and every heartbeat interval, `ReapExpiredLeases` returns deliveries from dead workers back to `pending`. On graceful `SIGINT`/`SIGTERM`, in-flight deliveries either finish draining (up to 20s) or release their leases immediately.
- **Frozen plan without secrets**: `Delivery.Plan` snapshots rule metadata, target config, template version, frozen attachment rules, and variables at enqueue time—**never** channel credentials. Secrets are decrypted via AES-256-GCM only at attempt execution time inside `channels.Registry.ResolveForAttempt`.
- **Exponential backoff & fallback channels**: Retryable failures back off using `base_seconds * multiplier^(attempt-1)` capped at `max_seconds` with configurable jitter (defaults: `base_seconds=15`, `multiplier=2.0`, `max_seconds=1800`, `jitter=0.25`, `max_attempts=5`). If an action configures `fallback_channel_id` and `retry_policy.fallback_after`, attempts beyond that threshold automatically route through the fallback channel.
- **Rule auto-pause & bypass alerts**: If a rule enables `auto_pause_enabled`, consecutive terminal failures reaching `auto_pause_threshold` disable the rule, cancel remaining pending deliveries, and fire a bypass status notification (`internal/notify`) directly without re-entering the delivery queue.

### 4. Two-Stage `Store -> Notify` Pipeline

When a single rule has both **Storage** actions (`s3`) and **Notification** actions (`email`, `im`, `webhook`), `queue.Planner` automatically partitions execution:

1. **Stage 1 (Storage)**: Enqueued as `status = pending`, `stage = 1`.
2. **Stage 2 (Notifications)**: Enqueued as `status = staged`, `stage = 2`, `depends_on_id = <stage1_id>`, sharing a `pipeline_group_id`.
3. When Stage 1 completes, Watchpost atomically writes the S3 presigned GET URLs (or `public_base_url` links) into all dependent Stage 2 delivery attachment records and flips them from `staged` to `pending`, waking the worker pool immediately.
4. If Stage 1 fails terminally, dependent Stage 2 rows cascade to `failed`; if Stage 1 is canceled, dependent Stage 2 rows cascade to `canceled` (both record `ERR_STAGE_DEPENDENCY_FAILED` so downstream teams never receive broken links).

### 5. Declarative Pin-Based Garbage Collection

Rather than maintaining mutable reference counters that drift after crashes, Watchpost computes blob liveness declaratively via SQL (`internal/store/blobs.go`):

- A blob is **pinned** if any row in `delivery_blobs` links it to a delivery in `staged`, `pending`, or `running` status. Pinned blobs are never evicted.
- GC runs asynchronously after startup, hourly via the maintenance loop, and on demand via `POST /api/v1/storage/gc`.
- Each GC pass executes four deterministic steps:
  1. **Prune expired DB records** older than `WATCHPOST_STORAGE_RETENTION_DAYS` (default `30` days): deliveries, file events, expired sessions, expired signed downloads, and audit logs.
  2. **Evict expired unpinned blobs** older than `retentionDays` that have no active (unexpired) `signed_downloads`.
  3. **Enforce disk quota** (`WATCHPOST_MAX_BLOB_DISK_BYTES`, default `10 GiB`) across unpinned blobs older than a 5-minute upload grace window, evicting blobs without active download links first, then oldest `last_accessed`.
  4. **Sweep orphan files**: stale temporary files in `blobs/tmp/` (`> 15m`), unindexed files under `blobs/<shard>/` (`> 15m`), and any legacy `<DataDir>/snapshots/` files.

### 6. `O(1)` Streaming Invariant (`<= 16 MiB` per Worker)

Every artifact-handling path uses bounded streaming I/O:

| Stage | Streaming Mechanism | Buffer Size |
| :--- | :--- | :--- |
| Local file / HTTP ingest &rarr; CAS | `blob.PutFile` / `blob.PutReader` via `io.MultiWriter` | 64 KiB |
| S3 uploads (`<= 32 MiB`) | `io.NewSectionReader` single PUT | 64 KiB hash stream |
| S3 uploads (`> 32 MiB`) | Multipart Upload (`16 MiB` parts, auto-scaled above 160 GiB to stay `<= 10,000` parts) via two-pass `io.SectionReader` | 64 KiB hash stream |
| Email (`smtp`, `mailgun`, `resend`, `sendgrid`, `http_mail`) | `go-mail` file streaming / `io.Pipe` streaming multipart & Base64 JSON encoder | 64 KiB |
| IM (`discord`, `telegram`) | `io.Pipe` streaming `multipart/form-data` (`sendDocument` & `sendMediaGroup`) | 64 KiB |
| Webhook (`raw_file`, `multipart`) | Direct `*os.File` stream or `io.Pipe` multipart (disk-spooled in `blobs/tmp/` only when HMAC/OAuth2 needs pre-send hashing or retry) | 64 KiB |
| Signed downloads (`/d/{token}`) | `http.ServeContent` directly over read-only `*os.File` with HTTP Range support | OS/kernel streaming |
