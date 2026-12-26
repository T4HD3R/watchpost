---
description: "Operate Watchpost in production with health probes, project-specific Prometheus metrics, bypass status alerts, audit logs, CAS storage GC, and consistent SQLite backup and restore procedures."
---

# Observability & Maintenance

Watchpost ships built-in liveness/readiness probes, an isolated Prometheus metrics registry, structured `slog` logs, an administrative audit trail, CAS storage controls, and straightforward SQLite backup procedures.

## Health & Readiness Probes

| Endpoint | Auth | Healthy Response | Unhealthy Response |
| :--- | :--- | :--- | :--- |
| `GET /healthz` | Public | `200 OK` — `{"status":"ok","version":"1.0.0"}` | Process down |
| `GET /readyz` | Public | `200 OK` — `{"status":"ready"}` | `503 Service Unavailable` when SQLite `Ping` fails |

Healthy `GET /healthz` and `GET /readyz` requests are intentionally omitted from HTTP access logs to keep log volume clean.

## Prometheus Metrics (`GET /metrics`)

Watchpost exports Go runtime metrics, process collectors, and **project-specific `watchpost_*` metrics** from an isolated Prometheus registry (`internal/metrics/metrics.go`):

| Metric Name | Type | Labels | Description |
| :--- | :--- | :--- | :--- |
| `watchpost_deliveries_enqueued_total` | Counter | `trigger_kind`, `channel_category`, `channel_driver` | Total deliveries enqueued into SQLite. |
| `watchpost_deliveries_completed_total` | Counter | `status`, `channel_category`, `channel_driver`, `dry_run` | Total deliveries settled into `succeeded`, `failed`, `retried`, or `canceled`. |
| `watchpost_delivery_duration_seconds` | Histogram | `channel_category`, `channel_driver`, `status` | End-to-end delivery attempt duration (buckets: `0.05`s to `60`s). |
| `watchpost_delivery_attempts_total` | Counter | `channel_driver`, `status`, `error_code` | Total outbound attempts by driver, outcome, and stable error code (`none` on success). |
| `watchpost_rule_auto_pauses_total` | Counter | *(none)* | Total times rule auto-pause tripped after consecutive failures. |
| `watchpost_status_notifications_total` | Counter | `event`, `channel_driver`, `result` | Bypass alert outcomes (`sent`, `failed`, `deduped`). |
| `watchpost_queue_depth` | Gauge | `state` | Live queue counts (`staged`, `pending`, `retrying`, `running`, `failed`), cached for 5s. |
| `watchpost_queue_backlog_seconds` | Gauge | *(none)* | Age in seconds of the oldest due `pending` delivery. |

### Authentication for `/metrics`

By default (`WATCHPOST_METRICS_PUBLIC=false`), scraping `/metrics` requires a non-scoped bearer token (`Authorization: Bearer <token>`). Scoped or `ingest_only` `wpk_` keys always receive `403 Forbidden`.

Example Prometheus scrape config:

```yaml
scrape_configs:
  - job_name: watchpost
    metrics_path: /metrics
    static_configs:
      - targets: ["watchpost.internal:8080"]
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/secrets/watchpost_viewer_key
```

## Bypass Status Notifications

Configure operational alerts under **Settings &rarr; Notifications** (or `PUT /api/v1/settings/notifications`) to notify an IM, Email, or Webhook channel whenever:

- A delivery fails terminally (`on_delivery_failed`, default `true`),
- A delivery succeeds (`on_delivery_succeeded`, default `false`), or
- A rule trips auto-pause (`on_rule_auto_paused`, default `true`).

Status alerts bypass the delivery queue (so they still fire if the queue is backed up), automatically skip sending a failure alert through the exact channel that just failed, and deduplicate repeated alerts per `(event, rule, channel, error_code)` within `dedupe_window_seconds` (default `300s`).

## Audit Logs

Administrative and automated actions (logins, failed logins, user CRUD, API key creation/revocation, channel/rule/watch-source changes, manual `/run` and `/ingest` triggers, storage GC runs, and config import/export) are recorded in SQLite `audit_logs` and queryable by Admins via **Audit Logs** or `GET /api/v1/audit-logs?entity_type=&q=&limit=50`.

## CAS Storage Monitoring & Garbage Collection

Inspect current blob vault usage via **Settings &rarr; Storage** or `GET /api/v1/storage/stats`:

```json
{
  "blob_count": 412,
  "pinned_blob_count": 3,
  "total_disk_bytes": 1284920320,
  "pinned_disk_bytes": 18432000,
  "max_blob_disk_bytes": 10737418240,
  "signed_download_count": 29
}
```

Trigger an immediate GC pass anytime via `POST /api/v1/storage/gc` (returns `pruned_db_rows`, `evicted_blobs`, `reclaimed_bytes`, `swept_temp_files`, `swept_orphan_files`, and `swept_legacy_snapshots`).

## Backup & Restore

Because all state lives in `<DataDir>`, a **complete disaster-recovery backup** requires all three components captured consistently:

1. **SQLite database** (`<DataDir>/watchpost.sqlite3`): Because SQLite runs in `WAL` mode, **never** copy the `.sqlite3` file blindly while Watchpost is writing without capturing the `-wal` file or using SQLite's online backup API.
2. **Master encryption key** (`<DataDir>/.master.key` or your `WATCHPOST_MASTER_KEY` secret): Required to decrypt stored channel and OIDC secrets.
3. **CAS Blob Vault** (`<DataDir>/blobs/`): **Required** for full recovery. Any `pending`, `staged`, or `running` delivery with attachments (especially HTTP `/ingest` uploads that have no copy in a watch folder) depends on its enqueue-time CAS blob—missing blobs fail permanently with `ERR_ATTACHMENT_MISSING`. Active `/d/{token}` download links and retained historical attachments also read from `blobs/`.

::: warning Preserve the Original `WATCHPOST_DATA_DIR` Path Across Restores
In-flight and retained delivery attachment records store persisted `snapshot_path` locations under `<DataDir>/blobs/`. When restoring onto a new host or container, keep the same `WATCHPOST_DATA_DIR` path (for example `/data` in Docker or `/var/lib/watchpost/data` on systemd) so queued deliveries resolve their blobs cleanly.
:::

### Consistent Full Backup (Recommended)

Stop Watchpost briefly (or take an atomic filesystem/ZFS/LVM/EBS snapshot of `<DataDir>`) so SQLite and `blobs/` are point-in-time consistent:

```bash
# Cold backup with guaranteed SQLite + CAS consistency
systemctl stop watchpost
tar -czf "/backups/watchpost-full-$(date +%Y%m%d).tar.gz" -C /var/lib/watchpost data
systemctl start watchpost
```

### Online Config & Database-Only Backup (No In-Flight Attachment Guarantee)

If you only need to recover configuration, rules, and delivery history—and accept that in-flight queued attachments or active `/d/{token}` links will not survive without `blobs/`—you can run SQLite's online backup API without stopping Watchpost:

```bash
# Safe while Watchpost is running in WAL mode (captures DB + master key only)
sqlite3 /var/lib/watchpost/data/watchpost.sqlite3 \
  ".backup '/backups/watchpost-$(date +%Y%m%d).sqlite3'"
cp -p /var/lib/watchpost/data/.master.key /backups/watchpost.master.key
```

### Restore Procedure

1. Stop Watchpost (`systemctl stop watchpost` or `docker compose stop`).
2. With Watchpost stopped, remove stale `-wal` and `-shm` sidecars from the destination database directory before restoring the backup.
3. Restore `watchpost.sqlite3`, `.master.key` (mode `0600`), and `blobs/` into the original `WATCHPOST_DATA_DIR` path with matching ownership (`10001:10001` in Docker). For an atomic filesystem snapshot, also restore the matching `watchpost.sqlite3-wal` from the same snapshot if present—never mix database and WAL files from different snapshots (SQLite rebuilds the `-shm` index automatically when reopened).
4. Run `watchpost check --data-dir ...` to verify configuration and database connectivity, then start Watchpost.

### Portable Configuration Export / Import

To migrate rules, channels, templates, and watch sources across environments without moving raw SQLite files, use `GET /api/v1/settings/export` and `POST /api/v1/settings/import` (supports `dry_run: true` and name-based remapping; secrets are redacted on export and must be supplied in the target environment).

## Streaming pressure

`watchpost_transfers_active` counts occupied raw-transfer slots. `watchpost_transfers_rejected_total` counts requests shed at saturation. Honor Retry-After on 429; inspect disk and egress before raising concurrency.

## Transfer pressure and operator alerts

Scrape the protected metrics endpoint with a separate credential. Load the release-matched rule file in your Prometheus rule_files configuration. Alertmanager routes the resulting alerts, not the YAML rule file itself. The active gauge measures admitted transfers, not all sockets; busy responses include retry guidance.

```yaml
groups:
  - name: watchpost-delivery
    rules:
      - alert: WatchpostUnreachable
        expr: up{job="watchpost"} == 0
        for: 5m
        labels: { severity: warning }
        annotations: { summary: "Watchpost scrape failed; verify readiness and scrape credentials." }
      - alert: WatchpostTransferPressure
        expr: increase(watchpost_transfers_rejected_total[5m]) > 0
        for: 5m
        labels: { severity: warning }
        annotations: { summary: "Transfer slots are busy; inspect active transfers and client retry behavior." }
      - alert: WatchpostRuleAutoPaused
        expr: increase(watchpost_rule_auto_pauses_total[10m]) > 0
        labels: { severity: warning }
        annotations: { summary: "A rule paused following failures; diagnose a failed delivery before probing." }
```
