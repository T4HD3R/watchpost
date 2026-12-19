---
description: "Watchpost troubleshooting runbook for sandbox denials, internal SSRF allowlisting, production setup tokens, OIDC callbacks, oversized email attachments, NFS/SMB watching, and queue recovery."
---

# Troubleshooting Runbook

Fast diagnostics for the most common operational errors in Watchpost.

## 1. `ERR_PATH_OUTSIDE_SANDBOX` (`403 Forbidden`)

**Symptom**: Creating a Watch Source, previewing matches, or running a manual trigger returns `path "..." is outside configured watch roots` or `path "..." is inside a protected Watchpost data directory`.

**Causes & Fixes**:
- The configured path is not inside `WATCHPOST_WATCH_ROOTS` (default `./watch`, or `/watch` in Docker). Add the directory to `WATCHPOST_WATCH_ROOTS=/dir1,/dir2` and restart.
- A symlink inside your watched folder points outside `WATCHPOST_WATCH_ROOTS`. `PathSandbox` resolves symlinks before checking containment—either bind-mount the real target directory or copy the file into the watch root.
- The path points inside `WATCHPOST_DATA_DIR`. `DataDir` is unconditionally blocked even when `WATCHPOST_WATCH_ROOTS="*"`—never store watched user files inside `DataDir`.

---

## 2. `ERR_SSRF_BLOCKED` on Internal Webhooks, SMTP, MinIO, or OIDC

**Symptom**: Outbound delivery or channel test fails with `outbound connection to non-public IP ... is blocked by SSRF policy`.

**Cause**: Watchpost blocks loopback (`127.0.0.1`), RFC1918 private IPs (`10.x`, `172.16.x`, `192.168.x`), link-local (`169.254.x`), and CGNAT (`100.64.x`) at dial time by default.

**Fix (Recommended — Least Privilege)**: Allowlist only the exact internal hostnames you trust:

```bash
WATCHPOST_WEBHOOK_ALLOWED_HOSTS=minio.example.internal,smtp.example.internal,*.svc.example.internal
```

**Alternative (Isolated Trusted Networks Only)**: Set `WATCHPOST_WEBHOOK_ALLOW_PRIVATE=true`.

If you use an outbound corporate HTTP proxy, remember environment proxies are ignored by default unless `WATCHPOST_OUTBOUND_ALLOW_ENV_PROXY=true`.

---

## 3. Production `/setup` Demands a Setup Token

**Symptom**: Navigating to `/setup` on a fresh Docker or production deployment shows a required **Setup Token** field (`valid setup token is required to complete initial setup`).

**Cause**: Whenever `WATCHPOST_ENVIRONMENT=production` (even behind `127.0.0.1` reverse proxies), Watchpost enforces a bootstrap token so an exposed first-boot instance cannot be hijacked.

**Fix**: Read the generated `wpb_...` token from `<DataDir>/.setup.token`:

```bash
# Docker Compose
docker compose exec watchpost cat /data/.setup.token

# Bare metal / systemd
sudo cat /var/lib/watchpost/data/.setup.token
```

Alternatively, pass a predetermined secret via `WATCHPOST_SETUP_TOKEN` or create the initial administrator via `watchpost user create`.

---

## 4. OIDC `redirect_uri origin is not allowed` or Login Failure

**Symptom**: Clicking an OIDC login button fails with `redirect_uri origin is not allowed`, or callback fails with `OIDC id_token signature verification failed` / `no Watchpost account matches this OIDC identity`.

**Fixes**:
- **Origin mismatch**: Set `WATCHPOST_WEB_ORIGIN=https://watchpost.example.com` (exact scheme + host + non-default port) matching the URL users open in their browser, and register `https://watchpost.example.com/auth/oidc/callback/<slug>` in your IdP (you can copy the exact callback URL directly from the OIDC provider panel in the Web Console).
- **Internal IdP blocked**: If your Keycloak/Authentik/Dex server runs on a private IP, add its hostname to `WATCHPOST_WEBHOOK_ALLOWED_HOSTS` so Watchpost can fetch `/.well-known/openid-configuration`, `token_endpoint`, and `jwks_uri`.
- **Existing local user not linked**: Watchpost only auto-links an OIDC login to an existing local account by email when the verified `id_token` asserts `"email_verified": true`. Verify the user's email in the IdP so the claim is `true`.
- **New OIDC user has no local account**: Enable `auto_create_users: true` on the OIDC provider to allow just-in-time (JIT) provisioning of new Watchpost accounts (this creates new users rather than bypassing `email_verified` for linking existing local accounts).
- **Unsupported signing alg**: Watchpost's JWKS verifier supports `RS256` and `ES256` (`P-256`) and strictly rejects `alg: none`. Ensure your IdP signs ID tokens with `RS256` or `ES256`.

---

## 5. Email Attachment Too Large (`ERR_ATTACHMENT_TOO_LARGE`) or Broken `/d/{token}` Links

**Symptom A**: Email fails with `email attachments (...) exceed limit (...) and no download link is available`.
- **Fix**: Check whether `include_download_link` was explicitly set to `false` on the Email rule action. Removing that override (or adding a Stage 1 `s3` action to the rule) lets Watchpost automatically degrade oversized attachments (`> 25 MiB`) into a signed download-link callout.

**Symptom B**: Recipients receive a relative link `/d/wpd_...` instead of a clickable `https://...` URL.
- **Fix**: Set `WATCHPOST_WEB_ORIGIN=https://watchpost.example.com` and restart Watchpost.

**Symptom C**: Built-in `/d/{token}` returns `410 Gone`.
- **Fix**: Either the link passed `WATCHPOST_SIGNED_DOWNLOAD_TTL` (default `168h`), exhausted `max_downloads`, or the backing blob was evicted because `WATCHPOST_MAX_BLOB_DISK_BYTES` was too small for your workload. Increase `WATCHPOST_MAX_BLOB_DISK_BYTES` or pair the rule with an `s3` storage channel.

---

## 6. Watch Folder Not Detecting Files (NFS / SMB / Docker Bind Mounts)

**Symptom**: Files dropped into a mounted network share (NFS/CIFS/SMB) or certain Docker desktop volumes do not trigger `file_change` immediately.

**Cause**: Network filesystems often do not emit OS-level `inotify` events to mounted clients.

**Fixes**:
1. Set `WATCHPOST_WATCHER_BACKEND=polling` and tune `WATCHPOST_WATCHER_RECONCILE_INTERVAL=15s` (default `60s`).
2. Confirm container UID `10001` has read permissions on the mounted directory and files.
3. Verify the file isn't filtered out by `ignore_hidden: true`, `include_globs`, `exclude_globs`, or rule `path_pattern` using **Live Disk Match Preview** in the console.
4. Remember that files already present *before* a Watch Source was created (`mtime < created_at`) are baselined silently on first scan.

---

## 7. SQLite Lock / `database is locked` (`SQLITE_BUSY`)

**Symptom**: High-load spikes produce slow API responses or `database is locked` warnings.

**Causes & Fixes**:
- **Never run two Watchpost processes against the same `watchpost.sqlite3` file**, and **never place `WATCHPOST_DATA_DIR` on NFS/SMB** (SQLite WAL shared-memory locks require a local POSIX/NTFS filesystem).
- Verify Watchpost's data volume has adequate disk IOPS and free space.
- If running heavy concurrent read dashboards, increase `WATCHPOST_SQLITE_BUSY_TIMEOUT_MS` (default `15000`) and `WATCHPOST_SQLITE_READ_CONNS` (default `4`), or reduce `WATCHPOST_QUEUE_CONCURRENCY`.

---

## 8. Webhook Returns `3xx` Redirect Failure

**Symptom**: Webhook fails permanently with `webhook received HTTP 301/302/307 redirect; redirects are disabled to prevent credential leakage`.

**Fix**: Update the Webhook channel's `url` (or `url_override`) to the final canonical destination URL (for example `https://` instead of `http://`, or adding/removing a trailing slash).

---

## 9. Deliveries Stuck in `staged` or `running`

- **Stuck in `staged`**: The delivery is a Stage 2 notification waiting for its Stage 1 `s3` storage delivery (`depends_on_id`). Inspect the Stage 1 delivery—once it succeeds, Stage 2 releases automatically; if Stage 1 fails terminally, Stage 2 transitions to `failed`, and if Stage 1 is canceled, Stage 2 transitions to `canceled` (both record `ERR_STAGE_DEPENDENCY_FAILED`).
- **Stuck in `running`**: A worker may be streaming a multi-GB upload (normal while heartbeats renew the lease). If a process crashed ungracefully, Watchpost automatically reaps expired leases after `WATCHPOST_QUEUE_LEASE_DURATION` (default `120s`), or you can trigger an immediate reclaim via `POST /api/v1/deliveries/reap`.
