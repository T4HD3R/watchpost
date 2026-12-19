---
description: "Configure Watchpost's 5 native IM drivers (Slack, Feishu/Lark, DingTalk, Discord, and Telegram) with unified Format Studio cards, HMAC signing, and streaming file uploads."
---

# Instant Messaging Channels

<ChannelLogoStrip category="im" />

Watchpost provides **five native Instant Messaging drivers** (`internal/channels/im/`): `slack`, `feishu`, `dingtalk`, `discord`, and `telegram`.

All five drivers share the unified **IM Format Studio**, rendering one structured summary, adapted Markdown body, or custom raw JSON payload natively on each platform with live 5-platform preview (`POST /api/v1/composer/preview`).

## Shared Action Target Configuration (`target_config`)

Every IM rule action supports these common options:

| Field | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `format_mode` | `string` | `from_template` | `structured`, `markdown`, `raw_json`, or `from_template` (inherits template's `mode`, defaulting to `structured`). |
| `tone` | `string` | `info` | Visual accent tone: `info`, `success`, `warning`, or `danger` (maps to card header / embed border colors). |
| `locale` | `string` | `en` | Card field & button label language: `en` or `zh-CN`. |
| `summary_fields` | `string[]` | Default 6 fields | Ordered subset of `rule`, `action`, `trigger`, `file_name`, `file_path`, `file_size`, `file_event`, `file_sha256`, `file_mod_time`, `attachments`, `download_url`, `delivery_id`, `attempt`, `run_at`. |
| `markdown_template` | `string` | `""` | Inline Pongo2 Markdown template when using `markdown` mode without a saved template. |
| `raw_json_template` | `string` | `""` | Inline Pongo2 JSON template when using `raw_json` mode without a saved template. |
| `include_download_link` | `bool` | Driver default | Automatically `true` for `slack`, `feishu`, and `dingtalk` (when no S3 stage exists); opt-in for `discord` and `telegram`. |

---

## 1. `slack`

Delivers Slack Block Kit cards via **Incoming Webhooks** or the **Slack Web API** (`chat.postMessage`) with automatic `mrkdwn` dialect adaptation and primary download buttons.

### Channel Configuration

| Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `webhook_url` | `string` | `""` | **Yes** | Slack Incoming Webhook URL (`https://hooks.slack.com/services/...`). Required if `bot_token` is empty. |
| `bot_token` | `string` | `""` | **Yes** | Slack Bot OAuth token (`xoxb-...`) for Web API (`chat.postMessage`). Required if `webhook_url` is empty. |
| `default_channel` | `string` | `""` | No | Default Slack channel ID (e.g. `C0123456789`) when using `bot_token`. |
| `api_base_url` | `string` | `https://slack.com/api` | No | Optional Slack API base override. |
| `username` | `string` | `""` | No | Optional display username override. |
| `icon_emoji` | `string` | `""` | No | Optional icon emoji override (e.g. `:package:`). |
| `timeout_seconds` | `int` | `15` | No | HTTP request timeout. |

### Action-Specific `target_config`

- `channel`: Target Slack channel ID (activates Web API mode automatically if `bot_token` is configured).
- `thread_ts`: Reply inside an existing Slack thread (Web API mode).

**Card details**: Structured mode automatically chunks fields into groups of 10 per Block Kit `section` block (Slack's hard limit) and renders primary-styled download buttons plus an **Inspect Delivery** button when `WATCHPOST_WEB_ORIGIN` is set.

---

## 2. `feishu` (Feishu / Lark)

Delivers Feishu Interactive Cards (`msg_type: "interactive"`) to Custom Bot webhooks with automatic v2 HMAC-SHA256 signing and `lark_md` adaptation.

### Channel Configuration

| Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `webhook_url` | `string` | *(required)* | **Yes** | Feishu / Lark Custom Bot webhook URL. |
| `secret` | `string` | `""` | **Yes** | Optional Bot signing secret. Watchpost computes `Base64(HMAC-SHA256("<unix_sec>\n<secret>", ""))` and injects `timestamp` and `sign` into the JSON body. |
| `timeout_seconds` | `int` | `15` | No | HTTP request timeout. |

**Card details**: Tone maps to Feishu header templates (`info` &rarr; `blue`, `success` &rarr; `green`, `warning` &rarr; `orange`, `danger` &rarr; `red`). Short fields (`<= 36` bytes) render side-by-side (`is_short: true`), and download links render as primary interactive card buttons. Feishu rate-limit codes (`9499`, `11232`) are automatically retried.

---

## 3. `dingtalk`

Delivers `actionCard` (when download or detail URLs exist) or `markdown` messages to DingTalk group Custom Robot webhooks with automatic millisecond timestamp + HMAC-SHA256 query signing.

### Channel Configuration

| Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `webhook_url` | `string` | *(required)* | **Yes** | DingTalk robot webhook URL (`https://oapi.dingtalk.com/robot/send?access_token=...`). |
| `secret` | `string` | `""` | **Yes** | Optional signing secret (`SEC...`). Appends `&timestamp=<ms>&sign=<base64_hmac>` automatically. |
| `timeout_seconds` | `int` | `15` | No | HTTP request timeout. |

### Action-Specific `target_config`

- `at_mobiles` (`string[]`): Mention group members by mobile number (`at.atMobiles` in markdown mode).
- `at_user_ids` (`string[]`): Mention group members by DingTalk user ID (`at.atUserIds`).
- `at_all` (`bool`): Mention everyone (`at.isAtAll: true`).

**Card details**: `DialectDingTalk` appends two-space hard line breaks automatically so multi-line summaries render cleanly inside DingTalk clients. Single links use `singleTitle` / `singleURL`; multiple download links switch automatically to stacked `btns` (`btnOrientation: "0"`). DingTalk rate-limit (`errcode: 130101`) and server-busy (`-1`) responses retry automatically.

---

## 4. `discord`

Delivers Rich Embeds, Markdown messages, raw JSON, or **streaming multipart file uploads** to Discord webhooks (`?wait=true` is appended automatically so Discord returns the created message ID).

### Channel Configuration

| Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `webhook_url` | `string` | *(required)* | **Yes** | Discord channel webhook URL (`https://discord.com/api/webhooks/...`). |
| `username` | `string` | `""` | No | Optional webhook display username override. |
| `avatar_url` | `string` | `""` | No | Optional webhook avatar image URL. |
| `timeout_seconds` | `int` | `30` | No | Response header timeout (`15s` for test probe). |

### Action-Specific `target_config`

- `thread_id` (`string`): Post into a specific Discord forum post or thread (`?thread_id=...`).
- `upload_attachments` (`bool`): When `true`, streams all non-`LinkOnly` CAS blobs as `files[0]`, `files[1]`, ... alongside `payload_json` over an `io.Pipe` multipart stream (`64 KiB` buffer).

**Card details**: Embeds map tone to hex colors (`info` `#2563EB`, `success` `#16A34A`, `warning` `#D97706`, `danger` `#DC2626`), link the embed title to the primary download URL (or delivery detail URL), and enforce Discord's character limits (`256` title, `4096` description, `2000` content) on UTF-8 rune boundaries.

---

## 5. `telegram`

Delivers HTML or MarkdownV2 messages, inline keyboard URL buttons, and **streaming atomic document uploads** via the Telegram Bot API.

### Channel Configuration

| Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `bot_token` | `string` | *(required)* | **Yes** | Telegram Bot token from `@BotFather` (automatically redacted as `***` in all error messages). |
| `default_chat_id` | `string` | `""` | No | Default target chat ID, group ID (`-100...`), or `@channelusername`. |
| `parse_mode` | `string` | `HTML` | No | `HTML` (recommended, safe tag-aware truncation) or `MarkdownV2`. |
| `disable_notification` | `bool` | `false` | No | Send silently without sound notification. |
| `api_base_url` | `string` | `https://api.telegram.org` | No | Optional custom Local Bot API Server URL (useful for files > 50 MiB). |
| `timeout_seconds` | `int` | `30` | No | Response header timeout (`15s` for `getMe` test). |

### Action-Specific `target_config`

- `chat_id` (`string`): Target chat ID (overrides `default_chat_id`).
- `message_thread_id` (`int`): Target topic ID inside a Telegram Forum supergroup.
- `upload_attachments` (`bool`): Enable streaming binary document uploads directly from CAS blobs.

### Atomic Single-File & Multi-File Uploads (`sendDocument` & `sendMediaGroup`)

When `upload_attachments: true`:

- **1 attachment**: Calls `sendDocument` once with the formatted caption (tag-safe truncated to Telegram's 1024-byte caption limit) and inline keyboard buttons (`reply_markup`)—no separate duplicate `sendMessage`.
- **2+ attachments**: Streams batches of up to 10 documents atomically via `sendMediaGroup` (`attach://file0` .. `attach://file9`). Because Telegram's `sendMediaGroup` does not accept `reply_markup`, Watchpost automatically appends clickable download links into the group caption on the last item of the first batch.
