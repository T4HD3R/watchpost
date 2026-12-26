---
description: "Avoid 25 MiB email attachment bounces with Watchpost's two-stage S3 presigned URLs and built-in /d/{token} HTTP-Range resumable download vault."
---

# Signed Downloads & Download Vault

Sending multi-megabyte binaries directly over email or chat channels is brittle: SMTP servers reject messages over 25 MiB, chat webhooks have strict file caps, and re-uploading the same file to multiple recipients wastes bandwidth.

Watchpost solves this with two seamless signed-download paths—one backed by your own S3-compatible bucket and one built directly into Watchpost with zero external infrastructure.

## Comparison: S3 Presigned URLs vs. Built-in Download Vault

| Capability | Stage 1 S3 Presigned URLs | Built-in `/d/{token}` Download Vault |
| :--- | :--- | :--- |
| External infrastructure required | S3-compatible bucket (AWS S3, R2, MinIO, B2) | None (streams directly from `<DataDir>/blobs/`) |
| Activation | Automatic whenever a rule has an `s3` action + Email/IM/Webhook actions | Automatic for Slack/Feishu/DingTalk, Email `> max_attachment_bytes`, or `include_download_link: true` |
| Link format | SigV4 presigned GET URL (or `public_base_url/<key>`) | `<WATCHPOST_WEB_ORIGIN>/d/wpd_...` |
| TTL bounds | `60s` to `604800s` (7 days SigV4 max, default `604800s`) | `WATCHPOST_SIGNED_DOWNLOAD_TTL` (default `168h` / 7 days) |
| Resumable HTTP Range | Provided by object store | Built-in via `http.ServeContent` with range-safe download counting |
| Download count limit | N/A | Enforced via `max_downloads` in DB/serving (`0` = unlimited until expiry; v1.0 auto-minted links default to `0`) |

## Path 1: Two-Stage S3 Presigned URLs

When a rule contains an `s3` channel action alongside one or more Email, IM, or Webhook actions:

1. Watchpost marks the S3 delivery as **Stage 1 (`pending`)** and all notification deliveries as **Stage 2 (`staged`)** linked via `depends_on_id`.
2. After uploading the artifact (single PUT `<= 32 MiB`, or 16 MiB-part Multipart Upload `> 32 MiB`), the S3 driver computes either:
   - A pure-Go **AWS Signature Version 4 presigned GET URL** (`X-Amz-Algorithm=AWS4-HMAC-SHA256`, `X-Amz-Expires` clamped to `[60s, 604800s]`), or
   - A clean public URL (`<public_base_url>/<encoded_object_key>`) when `public_base_url` is configured on the S3 channel (ideal for Cloudflare R2 custom domains or CDN frontends).
3. Watchpost atomically injects each artifact's `download_url` into the Stage 2 delivery attachments and transitions them to `pending`.
4. Stage 2 templates receive `{{ download_url }}` (first artifact) and `{{ att.download_url }}` per attachment, while IM cards automatically render native download buttons.

## Path 2: Built-in `/d/{token}` Download Vault

When a rule does **not** include an S3 storage stage, Watchpost automatically mints a cryptographically random opaque token (`wpd_...`) at enqueue time when any of the following holds (`internal/queue/planner.go`):

- The target action explicitly sets `target_config.include_download_link: true`.
- The channel driver is **`slack`**, **`feishu`**, or **`dingtalk`** (which have no direct webhook file attachment upload), unless `include_download_link: false` is set explicitly.
- The channel category is **`email`** and total binary attachment bytes exceed the channel's `max_attachment_bytes` (when unset on the channel, the planner uses `WATCHPOST_MAX_ATTACHMENT_BYTES`, default `25 MiB`; see [Configuration Reference](/operations/configuration#payload-limits-cas-storage-mail-defaults) regarding syncing channel limits above 25 MiB), unless `include_download_link: false`.

::: warning Always Set `WATCHPOST_WEB_ORIGIN` in Production
Watchpost constructs `/d/{token}` links using `WATCHPOST_WEB_ORIGIN` (for example `https://watchpost.example.com/d/wpd_...`). On HTTP `/ingest` calls when `WATCHPOST_WEB_ORIGIN` is empty, Watchpost falls back to the incoming request's `Host` and `X-Forwarded-Proto`. For `file_change` and `schedule` rules, omitting `WATCHPOST_WEB_ORIGIN` produces a relative `/d/wpd_...` path that recipients cannot click in external email or chat clients.
:::

### Token Storage & Lifecycle

- Lookup rows in `signed_downloads` store the **SHA-256 hash** (`signed_downloads.token_hash`) of the raw `wpd_...` token. Full generated download URLs are also stored in `deliveries.attachments_json` and rendered notification bodies, so protect `watchpost.sqlite3` and its backups as sensitive data while links remain active.
- Active (unexpired) signed downloads protect their backing CAS blob from retention expiry during GC (and are deprioritized last under disk quota pressure).
- Expired tokens or exhausted `max_downloads` links return **`410 Gone`** with `application/problem+json`.

### HTTP Range Resume & Range-Safe Counting

`GET /d/{token}` and `HEAD /d/{token}` stream directly from the read-only CAS blob `*os.File` via Go's `http.ServeContent`:

- Clients (`curl -C -`, browsers, download managers) can pause and resume multi-gigabyte downloads seamlessly using `Range` headers (`206 Partial Content`).
- `HEAD` requests never increment `download_count`.
- **Range-safe counting**: Watchpost only increments `download_count` on full `GET` requests or `Range: bytes=0-...` requests. Continuation chunks (e.g. `Range: bytes=1048576-2097151`) never burn a `max_downloads=1` limit mid-transfer.

### Hardened Download Response Headers

Every `/d/{token}` and operator attachment download enforces strict browser sandboxing headers so uploaded HTML, SVG, or script files can never execute in Watchpost's origin:

```http
Content-Type: <detected MIME or application/octet-stream>
Content-Disposition: attachment; filename="<ascii_safe>"; filename*=UTF-8''<url_encoded>
X-Content-Type-Options: nosniff
Content-Security-Policy: default-src 'none'; sandbox
Cache-Control: private, no-store
```

## Automatic Email Attachment Fallback (`> 25 MiB`)

When an Email delivery (`smtp`, `resend`, `sendgrid`, `mailgun`, or `http_mail`) has binary attachments whose combined size exceeds the channel's `max_attachment_bytes` (default `25 MiB`):

1. If download links are available (from Stage 1 S3 or built-in `/d/{token}`), Watchpost **automatically strips the oversized binary attachments** and injects a styled download-link callout directly inside the 600px HTML email card (and appends plain-text links to the `text/plain` body).
2. The delivery completes cleanly with `response_summary.degraded_to_links: true`—zero SMTP bounce errors.
3. If `include_download_link: false` was explicitly set and no S3 link exists, Watchpost fails permanently with `ERR_ATTACHMENT_TOO_LARGE`.

## Operator Console Downloads (Short-Lived Tickets)

Authenticated operators inspecting historical deliveries in the Web Console can download any retained CAS attachment via a two-step native browser streaming flow:

1. `POST /api/v1/deliveries/{id}/attachments/{index}/ticket` issues a **60-second** HMAC-SHA256 signed ticket scoped strictly to `(delivery_id, attachment_index, exp)`.
2. The browser navigates directly to `GET /api/v1/deliveries/{id}/attachments/{index}/download?ticket=...`, streaming the file natively without placing long-lived session tokens in URLs or buffering bytes in JavaScript memory.
3. API clients can also call the download endpoint directly with an `Authorization: Bearer ...` header.

## Recipient page

In a delivery, select a retained attachment. Preview its filename and expiry before issuing a link. The recipient page shows file size, SHA-256 and absolute UTC expiration; the raw download continues to support HTTP Range. Treat the entire URL as a bearer credential, not a public ticket reference.


## Managed recipient links

Quick Share accepts one or more retained files; multipart supports an optional JSON policy before the repeated file parts. Lists expose metadata, never stored bearer URLs or password hashes. Protected links require a short-lived HttpOnly cookie, separate from the operator session. An individual download supports Range; a streamed ZIP is sequential, cannot resume and consumes one admission. A capped file resumed by Range must retain the transfer cookie. Only active links pin blobs against eviction. Request an extension before an expired blob is reclaimed.
