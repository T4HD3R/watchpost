---
description: "Watchpost CLI reference for serve, check, user create, openapi, and version commands and flags."
---

# CLI Reference

Watchpost compiles into a single self-contained executable (`cmd/watchpost/main.go`). Running `watchpost` with no arguments defaults to `watchpost serve`.

## Command Overview

```text
watchpost serve [flags]            Start all-in-one server (HTTP API + UI + Watcher + Scheduler + Worker)
watchpost check [flags]            Validate configuration, SQLite database, watch roots, and drivers
watchpost user create [flags]      Create a user account headlessly (automation or emergency recovery)
watchpost openapi                  Print Huma-generated OpenAPI 3.1 schema JSON to stdout
watchpost version                  Print build version (also --version, -v)
watchpost help                     Print usage summary (also --help, -h)
```

---

## `watchpost serve`

Starts the complete Watchpost runtime in one process: HTTP API + embedded React Web Console, directory watcher, cron scheduler, delivery worker pool, and hourly storage GC maintenance loop.

### Flags

| Flag | Overrides Env Var | Default | Description |
| :--- | :--- | :--- | :--- |
| `--addr` | `WATCHPOST_HTTP_ADDR` | `127.0.0.1:8080` | HTTP listen address (`host:port`). |
| `--data-dir` | `WATCHPOST_DATA_DIR` | `./data` | Data directory for `watchpost.sqlite3`, CAS `blobs/`, `.master.key`, and `.setup.token`. |
| `--watch-root` | `WATCHPOST_WATCH_ROOTS` | `./watch` | Comma-separated allowed watch roots (or `*` to allow all directories except `DataDir`). |

### Example

```bash
watchpost serve \
  --addr 127.0.0.1:8080 \
  --data-dir /var/lib/watchpost/data \
  --watch-root /srv/reports,/srv/exports
```

On `SIGINT` or `SIGTERM`, Watchpost initiates a graceful shutdown (up to 20 seconds): stops accepting new HTTP connections, drains active workers or releases uncompleted leases back to `pending`, and closes SQLite cleanly.

---

## `watchpost check`

Validates configuration loading (`WATCHPOST_CONFIG` + `WATCHPOST_*` + flags), initializes `PathSandbox`, opens and pings SQLite, and prints registered channel drivers. Ideal for CI smoke checks and systemd `ExecStartPre` validation.

### Flags

Accepts the same `--addr`, `--data-dir`, and `--watch-root` flags as `watchpost serve`.

### Example Output

```bash
$ watchpost check --data-dir ./data --watch-root ./watch
OK  database: data/watchpost.sqlite3
OK  watch_roots: [/path/to/watch] (unrestricted=false)
OK  drivers: [dingtalk discord feishu http_mail mailgun resend s3 sendgrid slack smtp telegram webhook]
```

Exits with code `0` on success or `1` on configuration, sandbox, or database failure.

---

## `watchpost user create`

Creates a local user account directly in SQLite. Useful for automated headless provisioning or emergency admin recovery without touching the `/setup` web screen.

### Flags

| Flag | Required | Default | Description |
| :--- | :--- | :--- | :--- |
| `--username` | **Yes** | `""` | Unique username. |
| `--password` | **Yes** | `""` | Password (minimum 8 characters; hashed with bcrypt). |
| `--email` | No | `""` | Optional email address (used for OIDC email matching when `email_verified: true`). |
| `--role` | No | `admin` | Role: `admin`, `operator`, or `viewer`. |
| `--data-dir` | No | `WATCHPOST_DATA_DIR` (`./data`) | Watchpost data directory containing `watchpost.sqlite3`. |

### Example

```bash
watchpost user create \
  --username ops-admin \
  --email ops@example.com \
  --password 'replace-with-strong-passphrase' \
  --role admin \
  --data-dir /var/lib/watchpost/data
```

---

## `watchpost openapi`

Serializes the live Huma v2 OpenAPI 3.1.0 JSON schema to `stdout` without requiring a running database or filesystem paths.

```bash
# Save a local copy of the contract
watchpost openapi > openapi.json
```

---

## `watchpost version`

Prints the build version injected via `-ldflags="-X github.com/T4HD3R/watchpost/internal/app.Version=..."` (also accepts `--version` or `-v`):

```bash
$ watchpost version
watchpost 1.0.0
```

## Automation commands

```sh
watchpost version --json
watchpost config validate --json
watchpost doctor --json
watchpost status --url http://127.0.0.1:8080 --json
watchpost serve --dry-run --json
watchpost check --dry-run --json
watchpost backup --from "$DATA" --to "$BUNDLE" --dry-run --json
watchpost restore --from "$BUNDLE" --to "$NEW" --dry-run --json
watchpost share --delivery "$ID" --index 0 --ttl-seconds 900 --dry-run --json
watchpost mcp --url http://127.0.0.1:8080
```

New operations commands exit 0 on success, 1 on execution failure, 2 for usage/configuration, or 3 for a failed status probe. Backup, restore and share default to preview; pass `--apply` to execute. Prefer `user create --password-stdin` over exposing a password in process arguments.

[Safe automation](../operations/agent) · [Offline recovery](../operations/recovery)
