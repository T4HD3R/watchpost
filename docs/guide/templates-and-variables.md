---
description: "Reference for Watchpost's sandboxed Pongo2 template variables, visual Email Block/Markdown/HTML composer, 5-platform IM Format Studio, S3 object key templates, and Webhook JSON templates."
---

# Templates & Variables

Watchpost uses a sandboxed [Pongo2](https://github.com/flosch/pongo2) (Jinja2/Django-style) template engine (`internal/composer`) paired with Goldmark GFM Markdown rendering and platform-specific Markdown dialect adapters.

## Sandbox Guarantees

Templates are strictly isolated to prevent server-side template injection (SSTI) and memory abuse:

- **Filesystem loading disabled**: A `denyLoader` blocks all disk access.
- **Dangerous tags banned**: `include`, `extends`, `ssi`, `import`, `from`, `macro`, and `lorem` are banned at compile time.
- **512 KiB rendered output limit**: Templates that expand beyond 512 KiB abort with `ERR_TEMPLATE_SYNTAX`.
- **URL & color sanitization**: Button URLs and logo URLs allow only `http://`, `https://` (and `mailto:` on buttons). Brand accent colors must match 3- or 6-digit `#hex`.
- **Undeclared variable detection**: Preview calls (`POST /api/v1/templates/preview`) return an `undeclared_variables` list so typos like `{{ file.nam }}` are caught before saving.

## Verified Template Variable Context

Every template mode receives the exact context constructed by `composer.BuildContext` (`internal/composer/composer.go`):

| Variable | Type | Description |
| :--- | :--- | :--- |
| `{{ file.name }}` | string | Basename of the triggering or ingested file (e.g. `report.pdf`). |
| `{{ file.stem }}` | string | Filename without extension (e.g. `report`). |
| `{{ file.ext }}` | string | File extension including dot (e.g. `.pdf`). |
| `{{ file.relative_path }}` | string | Slash-normalized path relative to the Watch Source root. |
| `{{ file.path }}` | string | Resolved path (present for watch/manual triggers; empty for HTTP ingest). |
| `{{ file.size }}` | int64 | Exact byte size of the file. |
| `{{ file.size_human }}` | string | Human-readable size (e.g. `14.2 MiB`). |
| `{{ file.sha256 }}` | string | Hex-encoded SHA-256 digest of the file. |
| `{{ file.mod_time }}` | string | Modification timestamp formatted in the rule's timezone (`2006-01-02 15:04:05 MST`). |
| `{{ file.event }}` | string | Event origin: `created`, `modified`, `manual`, or `ingest`. |
| `{{ rule.id }}` | string | Rule identifier. |
| `{{ rule.name }}` | string | Rule display name. |
| `{{ action.id }}` | string | Action identifier. |
| `{{ action.name }}` | string | Action display name. |
| `{{ delivery.id }}` | string | Delivery record identifier. |
| `{{ delivery.attempt }}` | int | Current 1-based attempt number. |
| `{{ delivery.trigger_kind }}` | string | `file_change`, `schedule`, or `manual`. |
| `{{ delivery.run_at }}` | string | UTC RFC3339 execution timestamp. |
| `{{ delivery.run_at_display }}` | string | Execution timestamp formatted in the rule's timezone (`2006-01-02 15:04:05 MST`). |
| `{{ delivery.detail_url }}` | string | Link to `<WATCHPOST_WEB_ORIGIN>/deliveries/<id>` when `WATCHPOST_WEB_ORIGIN` is set. |
| `{{ download_url }}` | string | First available S3 presigned URL or `/d/{token}` download link across attachments. |
| `{{ attachments }}` | list | Array of objects with `source_name`, `delivered_name`, `size`, `size_human`, `sha256`, `blob_sha256`, `content_type`, and `download_url`. |
| `{{ vars.<key> }}` | any | Custom key/value variables from Rule `variables` merged with runtime `/ingest` or `/run` overrides. |
| `{{ brand.product_name }}` | string | Global brand product name (default `Watchpost`). |
| `{{ brand.logo_url }}` | string | Global brand logo URL. |
| `{{ brand.accent_color }}` | string | Global brand hex accent color (default `#18181b`). |
| `{{ brand.footer_text }}` | string | Global brand footer copy (default `Delivered by Watchpost`). |

::: tip Iterating Over Multiple Attachments
Use Pongo2 loops in Markdown, HTML, or JSON templates:

```jinja
{% for att in attachments %}
- **{{ att.delivered_name }}** ({{ att.size_human }}){% if att.download_url %} — [Download]({{ att.download_url }}){% endif %}
{% endfor %}
```
:::

## Email Composer Modes

Email templates support three rendering modes (`category: "email"`), plus global **Brand Settings** (`GET/PUT /api/v1/settings/branding`) and versioned revision history with one-click rollback (`GET /api/v1/templates/{id}/revisions`, `POST /api/v1/templates/{id}/rollback`):

### 1. Visual Blocks (`mode: "blocks"`)

Composes responsive 600px HTML email cards + clean plain-text fallbacks automatically across three themes: `clean`, `technical` (monospace metadata), and `branded` (top accent bar). Supported block types:

- `header`: `badge`, `title`, `subtitle`
- `markdown`: GFM `content`
- `key_value`: list of `{ label, value }` rows
- `attachments`: `title` (automatically renders delivered filenames, sizes, and `Download` links)
- `callout`: `content` + `tone` (`info` | `success` | `warning` | `danger`)
- `button`: `label`, `url`
- `divider`: horizontal separator
- `footer`: `text`

### 2. Markdown (`mode: "markdown"`)

Write GitHub-Flavored Markdown in `markdown_tpl` with Pongo2 variables. Watchpost converts it to HTML wrapped in the 600px email shell and sends the rendered Markdown as the `text/plain` alternative.

### 3. Custom HTML (`mode: "html"`)

Write full custom HTML in `html_tpl` (with Pongo2 HTML autoescaping enabled) and optional plain-text fallback in `text_tpl`.

::: info Built-In Templates
Watchpost seeds three starter templates on first boot: `file-delivery` (Email Blocks), `scheduled-report` (Email Blocks), and `im-summary-default` (IM Structured). Built-in templates are protected against deletion, can be edited with full version history and rollback, or duplicated (`POST /api/v1/templates/{id}/duplicate`) into independent custom templates.
:::

## Instant Messaging Formatting Modes

All five IM drivers (`slack`, `feishu`, `dingtalk`, `discord`, `telegram`) share three modes via `format_mode` (in Action `target_config` or template `mode`):

1. **`structured` (Default)**: Compiles a channel-agnostic `StructuredSummary` into native platform cards:
   - **Slack**: Block Kit `header`, `section` fields (chunked at 10 fields/section), `actions` buttons, and `context`.
   - **Feishu**: Interactive Card with tone-colored header (`blue` / `green` / `orange` / `red`), `lark_md` fields, and `action` buttons.
   - **DingTalk**: `actionCard` (single button or multi-button list when download/detail links exist) or `markdown` card.
   - **Discord**: Rich Embed with tone-colored border, inline fields, and clickable download links.
   - **Telegram**: Escaped HTML message with `inline_keyboard` URL buttons.
   - Customizable `summary_fields` (any subset of `rule`, `action`, `trigger`, `file_name`, `file_path`, `file_size`, `file_event`, `file_sha256`, `file_mod_time`, `attachments`, `download_url`, `delivery_id`, `attempt`, `run_at`), `tone` (`info` | `success` | `warning` | `danger`), and `locale` (`en` | `zh-CN`).
2. **`markdown`**: Adapts standard GFM Markdown automatically to each platform's dialect (`DialectSlackMrkdwn`, `DialectFeishu`, `DialectDingTalk`, `DialectTelegramHTML`, `DialectTelegramMDV2`, or `DialectStandard` for Discord) while preserving inline code spans and fenced code blocks.
3. **`raw_json`**: Renders a Pongo2 JSON template (`json_tpl` or `target_config.raw_json_template`), validates that the output parses as a JSON object, and posts it directly to the platform API.

Preview any IM, Webhook, or S3 format across all platforms without sending traffic using **Format Studio** (`POST /api/v1/composer/preview`).

## S3 Object Key Templates

S3 actions accept `target_config.key_template` (defaulting to `{{ attachment.delivered_name }}` or `{{ file.name }}`) combined with optional channel `prefix` / action `prefix_override`.

In addition to all standard Pongo2 variables and `{{ attachment.* }}` (`source_name`, `delivered_name`, `size`, `size_human`, `sha256`, `content_type`), S3 key templates expand single-brace shorthands before Pongo2 evaluation:

- Date shorthands (in rule timezone): `{YYYY}`, `{YY}`, `{MM}`, `{DD}`, `{HH}`, `{mm}`, `{ss}`, `{YYYYMMDD}`, `{YYYY-MM-DD}`
- File shorthands: `{file.name}`, `{filename}`, `{file.stem}`, `{file.ext}`

Example:

```text
reports/{YYYY}/{MM}/{DD}/{{ vars.env | default:"prod" }}/{file.stem}-{YYYYMMDD}{file.ext}
```

Watchpost normalizes backslashes, collapses duplicate slashes, and rejects any `..` path traversal segment.

## Webhook JSON Templates

Webhook actions in `json_template` mode evaluate `json_tpl` (or `target_config.payload_template`) with Pongo2 and validate that the rendered output is syntactically valid JSON before dispatching. See [Webhook Channel](/channels/webhook) for envelope schemas and signing details.
