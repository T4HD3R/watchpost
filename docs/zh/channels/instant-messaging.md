---
description: "Watchpost 5 种即时通讯渠道配置详解：Slack、飞书（Feishu/Lark）、钉钉（DingTalk）、Discord 与 Telegram，含签名校验、原生卡片与流式附件上传。"
---

# 即时通讯渠道（IM） {#instant-messaging-channels}

<ChannelLogoStrip category="im" />

Watchpost 原生支持 **5 种主流即时通讯驱动**（`internal/channels/im/`）：`slack`、`feishu`（飞书 / Lark）、`dingtalk`（钉钉）、`discord` 与 `telegram`。

5 大平台共用统一的 **IM 消息工作台（Format Studio）**，一份结构化摘要、Markdown 正文或自定义 JSON 模板即可在控制台实时预览 5 个平台的原生卡片效果（`POST /api/v1/composer/preview`）。

## 通用动作配置（`target_config`） {#shared-action-target-configuration-target-config}

所有 IM 规则动作均支持以下公共选项：

| 字段 | 类型 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `format_mode` | `string` | `from_template` | `structured`、`markdown`、`raw_json` 或 `from_template`（继承模板模式，默认 `structured`）。 |
| `tone` | `string` | `info` | 语义状态色：`info`、`success`、`warning` 或 `danger`（映射为各平台卡片标题色/边框色）。 |
| `locale` | `string` | `en` | 卡片字段与按钮文字语言：`en` 或 `zh-CN`。 |
| `summary_fields` | `string[]` | 默认 6 项 | 按序自选展示字段：`rule`、`action`、`trigger`、`file_name`、`file_path`、`file_size`、`file_event`、`file_sha256`、`file_mod_time`、`attachments`、`download_url`、`delivery_id`、`attempt`、`run_at`。 |
| `markdown_template` | `string` | `""` | `markdown` 模式下不绑定已保存模板时的内联 Pongo2 Markdown 模板。 |
| `raw_json_template` | `string` | `""` | `raw_json` 模式下不绑定已保存模板时的内联 Pongo2 JSON 模板。 |
| `include_download_link` | `bool` | 按驱动默认 | `slack`、`feishu`、`dingtalk` 在无 S3 阶段时默认 `true`；`discord` 与 `telegram` 按需开启。 |

---

## 1. `slack` {#_1-slack}

通过 **Incoming Webhooks** 或 **Slack Web API**（`chat.postMessage`）投递 Slack Block Kit 卡片，自动完成 `mrkdwn` 方言转换并渲染主下载按钮。

### 渠道配置 {#channel-configuration}

| 字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `webhook_url` | `string` | `""` | **是** | Slack Incoming Webhook 地址（`https://hooks.slack.com/services/...`）。`bot_token` 为空时必填。 |
| `bot_token` | `string` | `""` | **是** | Slack Bot OAuth 令牌（`xoxb-...`），用于 Web API 发消息。`webhook_url` 为空时必填。 |
| `default_channel` | `string` | `""` | 否 | 使用 `bot_token` 时的默认频道 ID（例如 `C0123456789`）。 |
| `api_base_url` | `string` | `https://slack.com/api` | 否 | 可选 Slack API 基础地址覆盖。 |
| `username` | `string` | `""` | 否 | 可选发信机器人显示名称。 |
| `icon_emoji` | `string` | `""` | 否 | 可选图标表情（例如 `:package:`）。 |
| `timeout_seconds` | `int` | `15` | 否 | HTTP 请求超时（秒）。 |

### 动作级 `target_config` {#action-specific-target-config}

- `channel`：目标 Slack 频道 ID（配置了 `bot_token` 时自动激活 Web API 模式）。
- `thread_ts`：回复到指定 Slack 讨论串（Web API 模式）。

**卡片特性**：`structured` 模式自动按每组 10 字段切分 Block Kit `section`（满足 Slack 硬上限），并渲染醒目主下载按钮；配置 `WATCHPOST_WEB_ORIGIN` 后还会附带 **查看投递详情** 按钮。

---

## 2. `feishu`（飞书 / Lark） {#_2-feishu-feishu-lark}

向飞书或 Lark 自定义群机器人 Webhook 投递原生交互卡片（`msg_type: "interactive"`），自动完成 v2 HMAC-SHA256 签名与 `lark_md` 适配。

### 渠道配置 {#channel-configuration-1}

| 字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `webhook_url` | `string` | *(必填)* | **是** | 飞书 / Lark 自定义机器人 Webhook 地址。 |
| `secret` | `string` | `""` | **是** | 可选签名校验密钥。Watchpost 自动计算 `Base64(HMAC-SHA256("<unix_sec>\n<secret>", ""))` 并将 `timestamp` 与 `sign` 注入 JSON 正文。 |
| `timeout_seconds` | `int` | `15` | 否 | HTTP 请求超时（秒）。 |

**卡片特性**：语义色调自动映射为飞书卡片顶栏模板（`info` &rarr; `blue`、`success` &rarr; `green`、`warning` &rarr; `orange`、`danger` &rarr; `red`）；短字段（`<= 36` 字节）自动双列排布（`is_short: true`）；下载链接渲染为主操作按钮；遇到飞书限流码（`9499`、`11232`）自动触发退避重试。

---

## 3. `dingtalk`（钉钉） {#_3-dingtalk}

向钉钉群自定义机器人 Webhook 投递 `actionCard`（存在下载或详情链接时）或 `markdown` 消息，自动计算毫秒时间戳 + HMAC-SHA256 查询参数签名。

### 渠道配置 {#channel-configuration-2}

| 字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `webhook_url` | `string` | *(必填)* | **是** | 钉钉机器人 Webhook 地址（`https://oapi.dingtalk.com/robot/send?access_token=...`）。 |
| `secret` | `string` | `""` | **是** | 可选加签密钥（`SEC...`），自动追加 `&timestamp=<ms>&sign=<base64_hmac>`。 |
| `timeout_seconds` | `int` | `15` | 否 | HTTP 请求超时（秒）。 |

### 动作级 `target_config` {#action-specific-target-config-1}

- `at_mobiles`（`string[]`）：按手机号 `@` 群成员（`markdown` 模式 `at.atMobiles`）。
- `at_user_ids`（`string[]`）：按钉钉 UserID `@` 群成员（`at.atUserIds`）。
- `at_all`（`bool`）：`@所有人`（`at.isAtAll: true`）。

**卡片特性**：`DialectDingTalk` 自动补充双空格硬换行，确保钉钉客户端多行摘要排版整齐；单链接使用 `singleTitle` / `singleURL`，多链接自动切换纵向按钮组 `btns`（`btnOrientation: "0"`）；钉钉限流（`errcode: 130101`）与系统繁忙（`-1`）自动重试。

---

## 4. `discord` {#_4-discord}

向 Discord 频道 Webhook 投递 Rich Embed、Markdown、自定义 JSON 或**流式 Multipart 文件直传**（自动附加 `?wait=true` 以获取消息 ID）。

### 渠道配置 {#channel-configuration-3}

| 字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `webhook_url` | `string` | *(必填)* | **是** | Discord 频道 Webhook 地址（`https://discord.com/api/webhooks/...`）。 |
| `username` | `string` | `""` | 否 | 可选显示用户名覆盖。 |
| `avatar_url` | `string` | `""` | 否 | 可选头像图片 URL。 |
| `timeout_seconds` | `int` | `30` | 否 | 响应头超时（测试探针为 `15s`）。 |

### 动作级 `target_config` {#action-specific-target-config-2}

- `thread_id`（`string`）：发送到指定论坛帖或子区讨论串（`?thread_id=...`）。
- `upload_attachments`（`bool`）：开启后，所有非仅链接（`LinkOnly`）的 CAS 附件将通过 64 KiB `io.Pipe` Multipart 以 `files[0]`、`files[1]` ... 与 `payload_json` 同步流式上传。

**卡片特性**：Embed 边框色映射语义状态（`info` `#2563EB`、`success` `#16A34A`、`warning` `#D97706`、`danger` `#DC2626`），标题自动绑定主下载链接，并按 UTF-8 字符边界安全截断以严格遵守 Discord 字数上限（标题 256、描述 4096、正文 2000）。

---

## 5. `telegram` {#_5-telegram}

通过 Telegram Bot API 投递 HTML / MarkdownV2 消息、内联键盘跳转按钮，以及**流式原子文档上传**。

### 渠道配置 {#channel-configuration-4}

| 字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `bot_token` | `string` | *(必填)* | **是** | `@BotFather` 签发的 Bot Token（所有错误信息中均自动脱敏为 `***`）。 |
| `default_chat_id` | `string` | `""` | 否 | 默认目标会话 ID、群组 ID（`-100...`）或 `@channelusername`。 |
| `parse_mode` | `string` | `HTML` | 否 | `HTML`（推荐，具备标签感知安全截断）或 `MarkdownV2`。 |
| `disable_notification` | `bool` | `false` | 否 | 静默发送，不触发提醒音效。 |
| `api_base_url` | `string` | `https://api.telegram.org` | 否 | 可选私有 Local Bot API Server 地址（用于突破 50 MiB 文件限制）。 |
| `timeout_seconds` | `int` | `30` | 否 | 响应头超时（`getMe` 测试为 `15s`）。 |

### 动作级 `target_config` {#action-specific-target-config-3}

- `chat_id`（`string`）：目标会话 ID（覆盖 `default_chat_id`）。
- `message_thread_id`（`int`）：Telegram 话题超级群中的目标 Topic ID。
- `upload_attachments`（`bool`）：开启直接从 CAS 保险库流式上传二进制文件。

### 单文件与多文件原子上传（`sendDocument` 与 `sendMediaGroup`） {#atomic-single-file-multi-file-uploads-senddocument-sendmediagroup}

当 `upload_attachments: true` 时：

- **1 个附件**：单次调用 `sendDocument` 附带安全截断的说明文字（遵守 1024 字节上限）与内联下载按钮（`reply_markup`），不额外多发一条 `sendMessage`。
- **2 个及以上附件**：每批最多 10 个文件通过 `sendMediaGroup`（`attach://file0` .. `attach://file9`）原子批量发送；由于 Telegram `sendMediaGroup` 不支持 `reply_markup`，Watchpost 自动把可点击下载链接附在首批最后一个文件的说明末尾。
