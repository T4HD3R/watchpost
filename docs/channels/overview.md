---
description: "Overview of Watchpost's 12 unified streaming delivery drivers across Email, Instant Messaging, S3 Object Storage, and Webhooks, including AES-256-GCM encryption, live tests, rate limiting, and fallback routing."
---

# Channel Overview

<ChannelLogoStrip category="all" />

Every outbound destination in Watchpost—whether it delivers to an inbox, a team chat room, an object store, or an HTTP service—shares a single unified `channels` table and Go `ChannelDriver` interface (`internal/channels/registry.go`).

## 12 Streaming Drivers at a Glance

| Category | Driver | Streaming / File Handling | Native Download Link Support |
| :--- | :--- | :--- | :--- |
| **Email (5)** | `smtp` | Streaming MIME file attachment (`go-mail`) | Auto-degrades to link callout above `max_attachment_bytes` |
| | `sendgrid` | `io.Pipe` streaming Base64 JSON (`64 KiB` buf) | Auto-degrades to link callout above `max_attachment_bytes` |
| | `resend` | `io.Pipe` streaming Base64 JSON (`64 KiB` buf) | Auto-degrades to link callout above `max_attachment_bytes` |
| | `mailgun` | `io.Pipe` streaming `multipart/form-data` | Auto-degrades to link callout above `max_attachment_bytes` |
| | `http_mail` | `io.Pipe` streaming Base64 JSON + custom auth header | Auto-degrades to link callout above `max_attachment_bytes` |
| **IM (5)** | `slack` | Incoming Webhook or Web API (`chat.postMessage`) | Built-in `/d/{token}` or S3 primary Block Kit buttons |
| | `feishu` | Custom Bot Webhook (v2 HMAC-SHA256) | Built-in `/d/{token}` or S3 Interactive Card buttons |
| | `dingtalk` | Custom Robot Webhook (ms timestamp + HMAC-SHA256) | Built-in `/d/{token}` or S3 ActionCard buttons |
| | `discord` | Webhook JSON or `io.Pipe` multipart (`upload_attachments`) | Rich Embed URL & download links field |
| | `telegram` | Bot API `sendMessage`, `sendDocument`, atomic `sendMediaGroup` | Inline keyboard URL buttons / caption links |
| **Storage (1)** | `s3` | Single PUT `<= 32 MiB`, 16 MiB Multipart `> 32 MiB` | Generates SigV4 presigned GET URL or `public_base_url` |
| **Webhook (1)** | `webhook` | `envelope`, `json_template`, `raw_file`, `multipart` (`<= 2 GiB`) | Includes `download_url` & `blob_sha256` in sanitized envelope |

## Shared Channel Capabilities

### Secret Encryption & Redaction at Rest

Each driver declares its exact `SecretFields()` (for example `password`, `api_key`, `webhook_url`, `bot_token`, `secret_access_key`, `hmac_secret`, `oauth2_client_secret`):

- Encrypted with **AES-256-GCM** (`enc:v1:<base64>`) using the 32-byte master key (`WATCHPOST_MASTER_KEY` or `<DataDir>/.master.key`).
- Masked as `********` in all API responses and UI forms. Updating a channel while leaving a field as `********` preserves the existing ciphertext untouched.
- Stripped from frozen `Delivery.Plan` snapshots and decrypted just-in-time at attempt execution. Never logged or stored in `delivery_attempts`.

### Live Connectivity Testing (`POST /api/v1/channels/{id}/test`)

Every driver implements a `Test` method so operators can validate credentials before binding rules:

- **`smtp`**: Dials and authenticates against the SMTP server (or sends a real test email if `test_recipient` is supplied).
- **`resend` / `sendgrid` / `mailgun` / `http_mail`**: Validates config; if `test_recipient` is omitted, returns `live_tested: false` honestly so channel health is never falsely marked green. Passing `test_recipient` sends a live verification email.
- **`slack`**: Calls `auth.test` in Bot Token mode or posts a test message to `webhook_url`.
- **`feishu` / `dingtalk` / `discord`**: Posts a connectivity test message to the configured webhook.
- **`telegram`**: Calls `GET /bot<token>/getMe`.
- **`s3`**: Executes a SigV4-signed `HEAD` bucket request (`HeadBucket`).
- **`webhook`**: Sends a signed `event: "channel.test"` JSON probe.

### Sliding-Window Rate Limiting

Set `rate_limit_per_minute` (`> 0`) on any channel to enforce an in-memory per-channel sliding-window cap. Exceeding the limit returns a retryable transient error without degrading channel health, letting the queue back off smoothly.

### Fallback Channel Routing & Health Tracking

- **Health indicators**: Watchpost tracks `consecutive_failures`, `last_success_at`, `last_failure_at`, `last_error_code`, and `last_error_message` on every channel (dry-runs and local rate-limit backoffs never skew health).
- **Fallback channels**: On any Rule Action, configure `fallback_channel_id` and `retry_policy.fallback_after` (for example, primary Resend channel for attempts 1–2, falling back to backup SMTP on attempt 3+).
- **Channel duplication**: `POST /api/v1/channels/{id}/duplicate` clones a channel including its encrypted credentials (created disabled and non-default) for fast staging/backup setup.

## Driver Guides

- [Email Channels](/channels/email) — `smtp`, `sendgrid`, `resend`, `mailgun`, `http_mail`
- [Instant Messaging Channels](/channels/instant-messaging) — `slack`, `feishu`, `dingtalk`, `discord`, `telegram`
- [Object Storage (S3)](/channels/object-storage) — AWS S3, Cloudflare R2, MinIO, Backblaze B2
- [Webhook Channel](/channels/webhook) — Payload modes, auth methods, and HMAC verification
