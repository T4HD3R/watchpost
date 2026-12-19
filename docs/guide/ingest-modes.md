---
description: "Explore Watchpost's three file ingest modes: real-time Watch Folders with settle debouncing and watermarks, timezone-aware Scheduled Collection with freshness checks, and HTTP Streaming Ingest."
---

# Ingest Modes

Watchpost supports three complementary ways to ingest artifacts into its CAS Blob Vault and delivery queue. Every mode feeds the same rule engine, template renderer, and 12 channel drivers.

## 1. Watch Folders (`file_change`)

Watch Folders monitor one or more directories inside `WATCHPOST_WATCH_ROOTS` and react automatically when files are created or modified.

### How Watching Works

- **Native OS events + Polling fallback**: Controlled by `WATCHPOST_WATCHER_BACKEND` (`auto`, `native`, or `polling`). In `auto` mode, Watchpost uses `fsnotify` (inotify / FSEvents / ReadDirectoryChangesW) and automatically falls back to polling when OS watchers are unavailable (for example, certain NFS/SMB mounts).
- **Settle debouncing**: Large files written incrementally or copied over SFTP are never read mid-write. Watchpost tracks each pending file's size and `mtime` every second and waits until both remain unchanged for `settle_seconds` (per Watch Source, defaulting to `WATCHPOST_WATCHER_SETTLE_SECONDS=5`).
- **Bounded hashing pool**: Settled files are hashed with SHA-256 by a bounded pool of 2 background workers (dispatch queue size 128), preventing I/O storms from starving the HTTP API or delivery queue.
- **Persistent SQLite watermarks (`watch_file_states`)**: Watchpost records each processed file's `(rel_path, size, mtime_unix_ns, sha256)` and `last_reconciled_at` in SQLite—committing only after rule planning succeeds.
  - On first scan of a brand-new Watch Source, pre-existing historical files (`mtime < created_at`) are recorded silently as a baseline rather than flooding channels.
  - Across multi-hour or multi-day downtime, startup and periodic reconciliation (`WATCHPOST_WATCHER_RECONCILE_INTERVAL`, default `60s`) catch up every new or modified file without emitting duplicates on restart.
  - Removed files are pruned from `watch_file_states` automatically during reconciliation.
- **On-demand scan**: Operators can trigger an immediate lookback scan (`WATCHPOST_WATCHER_RECONCILE_LOOKBACK`, default `5m`) via the console or `POST /api/v1/watch-sources/{id}/scan`.

### Watch Source & Rule Pattern Matching

Watch Sources filter coarsely via `include_globs`, `exclude_globs`, `events` (`created`, `modified`), `recursive`, and `ignore_hidden`. Rules bound to a Watch Source narrow further with `path_pattern`.

Supported pattern syntax (`internal/watcher/matching.go`):

| Syntax | Example | Behavior |
| :--- | :--- | :--- |
| Wildcard / All | `""`, `*`, `**`, `**/*` | Matches every file under the Watch Source. |
| Unified Glob | `reports/**/daily-*.pdf`, `*.csv` | Supports `*` (single segment), `?` (single char), `**` (multi-segment). Patterns without `/` match the basename. Windows `\` separators are normalized to `/`. |
| Date Tokens | `exports/{YYYY}/{MM}/report_{date-1:%Y%m%d}.csv` | Expanded in the rule's IANA timezone (or `WATCHPOST_DEFAULT_TIMEZONE`) before matching. |
| Explicit Regex | `regex:^invoices/202[0-9]-\d{2}/.*\.pdf$` | Prefix with `regex:` to evaluate a full Go RE2 regular expression against the slash-normalized relative path. |
| Legacy Regex | `^sales_.*\.xlsx$` | Patterns starting with `^`, ending with `$`, or containing `.*`, `\.`, `\d`, `\w`, `\s` remain compatible without the `regex:` prefix. |

### Supported Date Placeholders

Date placeholders work across Watch Source globs, Rule `path_pattern`, Attachment `pattern`, and `rename_replace`:

| Token | Meaning | Example (`2026-03-15 09:05:02`) |
| :--- | :--- | :--- |
| `{YYYY}` / `{YY}` | 4-digit / 2-digit year | `2026` / `26` |
| `{MM}` / `{DD}` | 2-digit month / day | `03` / `15` |
| `{HH}` / `{mm}` / `{ss}` | 24-hour / minute / second | `09` / `05` / `02` |
| `{date}` | ISO date (`%Y-%m-%d`) | `2026-03-15` |
| `{date-1}`, `{date+2}` | Offset by N days (`%Y-%m-%d`) | `2026-03-14`, `2026-03-17` |
| `{date:%Y%m%d}` | Custom strftime format (`%Y`, `%y`, `%m`, `%d`, `%H`, `%M`, `%S`) | `20260315` |
| `{date-1:%Y-%m-%d}` | Day offset + custom strftime format | `2026-03-14` |

### Live Disk Match Preview

Before saving a Watch Source or Rule, test patterns against live disk contents via the console or `POST /api/v1/watch-sources/preview-match`. Preview scans up to 500 entries inside `PathSandbox`, returns up to 50 newest matches, checks `max_age_minutes` freshness, and previews renamed `delivered_name` outputs without enqueuing deliveries.

---

## 2. Scheduled Collection (`schedule`)

Scheduled rules run on a standard 5-field cron expression (`minute hour day-of-month month day-of-week`, plus descriptors like `@daily` or `@hourly`) evaluated in the rule's IANA `timezone` (falling back to `WATCHPOST_DEFAULT_TIMEZONE`).

### Downtime-Safe Cron Execution

- The scheduler ticks every 15 seconds (`internal/scheduler/cron.go`).
- After extended downtime, Watchpost fires **at most the single most recent missed slot** rather than replaying dozens of stale historical runs.
- Each cron slot generates a deterministic idempotency key (`<rule_id>:<action_id>:cron:YYYYMMDDTHHMM`) to prevent duplicate enqueues.
- Validate expressions and preview the next 5 fire times via `POST /api/v1/rules/validate-cron`.

### Attachment Rules: Freshness, Required & Non-Destructive Rename

Scheduled rules bind to a `watch_source_id` and define one or more `attachment_rules` on each action:

```json
{
  "pattern": "exports/daily_summary_{date:%Y%m%d}*.pdf",
  "rename_pattern": "^daily_summary_(\\d{8})\\.pdf$",
  "rename_replace": "Executive-Summary-{1}.pdf",
  "required": true,
  "latest_only": true,
  "max_age_minutes": 180
}
```

| Field | Purpose |
| :--- | :--- |
| `pattern` | Glob (including `**`), relative to the rule's Watch Source root (or absolute inside `PathSandbox`). Supports date tokens and `{file}`, `{name}`, `{stem}` on `file_change` rules. |
| `required` | When `true`, fails the delivery permanently with `ERR_ATTACHMENT_MISSING` (or `ERR_ATTACHMENT_EXPIRED`) instead of silently sending an empty email or IM card. |
| `max_age_minutes` | Filters out files older than N minutes before selecting attachments. Prevents sending yesterday's report as today's. |
| `latest_only` | Sorts matched files newest `mtime` first (ties broken by filename descending, so `20260315` beats `20260314`) and keeps only the single newest match. |
| `rename_pattern` / `rename_replace` | Non-destructive Go RE2 regex substitution on the delivered filename (never modifies disk). Supports `{1}`, `{2}`, `{named_group}`, `{stem}`, `{ext}`, `{name}`, and date tokens. Path separators are stripped via `filepath.Base`. |

::: tip Enqueue-Time Date Freezing
Date placeholders inside `attachment_rules` are expanded and frozen at enqueue time in the rule's timezone. Even if a delivery retries after midnight, it continues using the exact CAS blobs captured when the slot fired.
:::

---

## 3. HTTP Streaming Ingest & Manual Trigger

For CI/CD pipelines, ETL jobs, or upstream services without shared filesystem mounts, Watchpost provides two API-driven entry points:

### HTTP Streaming Ingest (`POST /api/v1/rules/{id}/ingest`)

- Accepts `multipart/form-data` (one or more `file` / `files` parts plus optional `variables`, `recipients`, `url_override`, `dry_run`, and `idempotency_key` form fields) or raw binary `application/octet-stream` with an `X-Filename` header (or `?filename=`).
- Streams directly into the CAS Blob Vault via `http.MaxBytesReader` capped at `WATCHPOST_MAX_INGEST_BYTES` (default `2 GiB`) with 64 KiB memory buffers.
- Rejects disabled or auto-paused rules with `409 Conflict`, and rejects accidental `application/json` payloads with `400 Bad Request`.
- Supports `Idempotency-Key` header (returning `idempotent_replay: true` and the existing deliveries on retries) and least-privilege `wpk_...` API keys (`ingest_only: true`, `allowed_rule_ids`).
- Action `rename_pattern` / `rename_replace` rules are applied automatically to uploaded filenames. To send a metadata-only notification without attaching the uploaded binary, set `target_config.attach_triggered_file: false` **and** leave `attachment_rules` empty on that action (explicit `attachment_rules` still retain and process uploaded attachments).

See [HTTP Streaming Ingest](/api/streaming-ingest) for full `curl`, GitHub Actions, GitLab CI, Python, and Go examples.

### Manual Rule Run (`POST /api/v1/rules/{id}/run`)

Trigger any rule (`manual`, `schedule`, or `file_change`) on demand from the Web Console or API with optional runtime overrides:

- `source_path`: Optional local file path (validated by `PathSandbox`) to supply as `file.*` context.
- `recipients`: Override email `to` recipients for this run.
- `url_override`: Override webhook destination URL for this run.
- `variables`: Merge additional key/value pairs into `vars.*`.
- `dry_run`: Run template rendering and driver validation without dispatching external network traffic.
- `idempotency_key` (body or `Idempotency-Key` header): Deduplicate repeat manual triggers safely.
