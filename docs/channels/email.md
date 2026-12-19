---
description: "Configure Watchpost's 5 streaming email drivers (SMTP, Resend, SendGrid, Mailgun, and HTTP Mail) with attachment streaming and automatic signed-link fallback."
---

# Email Channels

<ChannelLogoStrip category="email" />

Watchpost ships **five streaming email drivers** (`internal/channels/email/driver.go`): `smtp`, `resend`, `sendgrid`, `mailgun`, and `http_mail`.

All five drivers share:
- Full `to`, `cc`, `bcc`, `reply_to`, and per-action `from_address` / `from_name` overrides (falling back to channel config, then `WATCHPOST_MAIL_FROM_ADDRESS` / `WATCHPOST_MAIL_FROM_NAME`).
- `O(1)` memory streaming for attachments (`go-mail` file attachment streaming for SMTP, 64 KiB `io.Pipe` streaming Base64 JSON for Resend/SendGrid/HTTP Mail, and 64 KiB `io.Pipe` streaming multipart for Mailgun).
- Automatic fallback to a styled download-link callout whenever total binary attachment bytes exceed `max_attachment_bytes` (default `25 MiB`) and S3 or `/d/{token}` links are present.
- Dial-time `SSRFPolicy` protection and `X-Watchpost-Delivery` header tracing.

## Action Target Configuration (`target_config`)

Every email rule action accepts these `target_config` fields:

| Field | Type | Required | Description |
| :--- | :--- | :--- | :--- |
| `to` | `string[]` | Yes | Primary recipient email addresses. Can be overridden per run via `/ingest` or `/run` `recipients`. |
| `cc` | `string[]` | No | Carbon-copy recipients. |
| `bcc` | `string[]` | No | Blind carbon-copy recipients. |
| `reply_to` | `string` | No | `Reply-To` address. |
| `from_address` | `string` | No | Per-action sender email override. |
| `from_name` | `string` | No | Per-action sender display name override. |
| `attach_triggered_file` | `bool` | No | Default `true`. Set `false` (and leave explicit `attachment_rules` empty on the action) to send notification-only emails without attaching the triggering/uploaded file. |
| `include_download_link` | `bool` | No | Force minting `/d/{token}` links even when attachments are under `max_attachment_bytes` (or set `false` to forbid fallback links). |

---

## 1. `smtp`

Direct SMTP delivery powered by `go-mail` with automatic auth discovery and SSRF-safe dialing (`security.NewSafeDialContext`).

| Config Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `host` | `string` | *(required)* | No | SMTP server hostname (e.g. `smtp.example.com`). |
| `port` | `int` | `587` | No | SMTP port (`587` STARTTLS, `465` implicit SSL/TLS, `25` relay). |
| `username` | `string` | `""` | No | Optional SMTP authentication username. |
| `password` | `string` | `""` | **Yes** | Optional SMTP password (encrypted at rest). |
| `use_ssl` | `bool` | `port == 465` | No | Use implicit TLS/SSL from connection start. |
| `starttls` | `bool` | `!use_ssl` | No | Enforce mandatory STARTTLS upgrade (set `false` only for plaintext local relays). |
| `from_address` | `string` | Global default | No | Channel default `From` email address. |
| `from_name` | `string` | Global default | No | Channel default `From` display name. |
| `max_attachment_bytes` | `int64` | `26214400` (25 MiB) | No | Per-channel attachment size threshold enforced by the email driver before download-link fallback. Always set this explicitly on the channel if you customize `WATCHPOST_MAX_ATTACHMENT_BYTES` above 25 MiB. |
| `timeout_seconds` | `int` | `30` | No | SMTP connection and send timeout. |

**Error classification**: Temporary 4xx SMTP rejections and network timeouts retry automatically; permanent 5xx SMTP rejections fail immediately without burning retries.

::: tip Local / Internal SMTP Relays
By default, `SSRFPolicy` blocks loopback (`127.0.0.1`) and RFC1918 private IPs. To send through an internal corporate SMTP relay, add its hostname to `WATCHPOST_WEBHOOK_ALLOWED_HOSTS` (preferred) or set `WATCHPOST_WEBHOOK_ALLOW_PRIVATE=true` on trusted internal networks.
:::

---

## 2. `resend`

Streams JSON + Base64-encoded attachments to the Resend Emails API (`POST https://api.resend.com/emails`).

| Config Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `api_key` | `string` | *(required)* | **Yes** | Resend API key (`re_...`), sent as `Authorization: Bearer <api_key>`. |
| `endpoint` | `string` | `https://api.resend.com/emails` | No | Optional custom endpoint override. |
| `from_address` | `string` | Global default | No | Verified sender email address. |
| `from_name` | `string` | Global default | No | Sender display name. |
| `max_attachment_bytes` | `int64` | `26214400` | No | Per-channel binary attachment cap. |
| `timeout_seconds` | `int` | `30` | No | Response header timeout (streaming body bounded by context). |

---

## 3. `sendgrid`

Streams SendGrid v3 Mail Send JSON (`POST https://api.sendgrid.com/v3/mail/send`) with `personalizations`, `content`, and streaming Base64 `attachments` (`disposition: "attachment"`).

| Config Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `api_key` | `string` | *(required)* | **Yes** | SendGrid API key (`SG....`), sent as `Authorization: Bearer <api_key>`. |
| `endpoint` | `string` | `https://api.sendgrid.com/v3/mail/send` | No | Optional custom endpoint override. |
| `from_address` | `string` | Global default | No | Verified sender email address. |
| `from_name` | `string` | Global default | No | Sender display name. |
| `max_attachment_bytes` | `int64` | `26214400` | No | Per-channel binary attachment cap. |
| `timeout_seconds` | `int` | `30` | No | Response header timeout. |

---

## 4. `mailgun`

Streams `multipart/form-data` with HTTP Basic Auth (`api:<api_key>`) to `<endpoint>/v3/<domain>/messages`.

| Config Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `api_key` | `string` | *(required)* | **Yes** | Mailgun private API key. |
| `domain` | `string` | *(required)* | No | Verified Mailgun sending domain (e.g. `mg.example.com`). |
| `endpoint` | `string` | `https://api.mailgun.net` | No | Set `https://api.eu.mailgun.net` for Mailgun EU region. |
| `from_address` | `string` | Global default | No | Sender email address. |
| `from_name` | `string` | Global default | No | Sender display name. |
| `max_attachment_bytes` | `int64` | `26214400` | No | Per-channel binary attachment cap. |
| `timeout_seconds` | `int` | `30` | No | Response header timeout. |

---

## 5. `http_mail`

Generic HTTP email gateway adapter for internal mail microservices or custom API bridges. Sends a JSON payload (`from`, `to`, `cc`, `bcc`, `reply_to`, `subject`, `html`, `text`, and streaming Base64 `attachments: [{filename, content_type, content}]`).

| Config Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `endpoint` | `string` | *(required)* | No | Target `http://` or `https://` endpoint URL. |
| `api_key` | `string` | `""` | **Yes** | Optional Bearer token (`Authorization: Bearer <api_key>`). |
| `auth_header_name` | `string` | `""` | No | Optional custom header name (e.g. `X-Mail-API-Key`). |
| `auth_header_value` | `string` | `""` | **Yes** | Value for `auth_header_name` (encrypted at rest). |
| `from_address` | `string` | Global default | No | Sender email address. |
| `from_name` | `string` | Global default | No | Sender display name. |
| `max_attachment_bytes` | `int64` | `26214400` | No | Per-channel binary attachment cap. |
| `timeout_seconds` | `int` | `30` | No | Response header timeout. |

## Live Testing HTTP Email Drivers

When testing `resend`, `sendgrid`, `mailgun`, or `http_mail` via the UI or API, provide `test_recipient` so Watchpost executes a real end-to-end send:

```bash
curl -X POST "https://watchpost.example.com/api/v1/channels/<channel_id>/test" \
  -H "Authorization: Bearer <session_or_admin_token>" \
  -H "Content-Type: application/json" \
  -d '{"test_recipient": "ops@example.com"}'
```
