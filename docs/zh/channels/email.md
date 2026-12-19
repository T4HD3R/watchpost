---
description: "Watchpost 5 种流式邮件渠道驱动详细配置：SMTP、Resend、SendGrid、Mailgun 与自定义 HTTP Mail 网关。"
---

# 邮件渠道 {#email-channels}

<ChannelLogoStrip category="email" />

Watchpost 内置 **5 种流式邮件驱动**（`internal/channels/email/driver.go`）：`smtp`、`resend`、`sendgrid`、`mailgun` 与 `http_mail`。

5 种驱动统一具备以下能力：

- 完整支持 `to`、`cc`、`bcc`、`reply_to` 以及动作级 `from_address` / `from_name` 覆盖（依次回退至渠道默认值与全局 `WATCHPOST_MAIL_FROM_ADDRESS` / `WATCHPOST_MAIL_FROM_NAME`）。
- 全链路 `O(1)` 恒定内存流式附件发送（SMTP 基于 `go-mail` 文件流；Resend / SendGrid / HTTP Mail 采用 64 KiB `io.Pipe` 流式 Base64 JSON；Mailgun 采用 64 KiB `io.Pipe` 流式 Multipart）。
- 附件总大小超过 `max_attachment_bytes`（默认 `25 MiB`）且具备 S3 或 `/d/{token}` 下载链接时，自动降级为邮件内精美下载链接提示卡片。
- 拨号级 `SSRFPolicy` 防护与 `X-Watchpost-Delivery` 追踪头。

## 动作目标配置（`target_config`） {#action-target-configuration-target-config}

所有邮件规则动作均支持以下 `target_config` 字段：

| 字段 | 类型 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| `to` | `string[]` | 是 | 主收件人邮箱列表。可在调用 `/ingest` 或 `/run` 时通过 `recipients` 动态覆盖。 |
| `cc` | `string[]` | 否 | 抄送收件人列表。 |
| `bcc` | `string[]` | 否 | 密送收件人列表。 |
| `reply_to` | `string` | 否 | `Reply-To` 回复地址。 |
| `from_address` | `string` | 否 | 覆盖本次动作的发件人邮箱。 |
| `from_name` | `string` | 否 | 覆盖本次动作的发件人显示名称。 |
| `attach_triggered_file` | `bool` | 否 | 默认 `true`。设为 `false`（且该动作未配显式 `attachment_rules`）时仅发通知邮件，不附带触发/上传文件。 |
| `include_download_link` | `bool` | 否 | 设为 `true` 时即使附件小于 `max_attachment_bytes` 也强制签发 `/d/{token}` 链接；设为 `false` 则禁止自动降级为链接。 |

---

## 1. `smtp` {#_1-smtp}

基于 `go-mail` 直连任意 SMTP 服务器，自动协商认证方式并经过 `security.NewSafeDialContext` SSRF 防护拨号。

| 配置字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `host` | `string` | *(必填)* | 否 | SMTP 服务器域名（例如 `smtp.example.com`）。 |
| `port` | `int` | `587` | 否 | SMTP 端口（`587` STARTTLS、`465` 隐式 SSL/TLS、`25` 中继）。 |
| `username` | `string` | `""` | 否 | 可选 SMTP 认证用户名。 |
| `password` | `string` | `""` | **是** | 可选 SMTP 密码（静态加密存储）。 |
| `use_ssl` | `bool` | `port == 465` | 否 | 建立连接即启用隐式 TLS/SSL。 |
| `starttls` | `bool` | `!use_ssl` | 否 | 强制升级 STARTTLS（仅本地明文中继需设为 `false`）。 |
| `from_address` | `string` | 全局默认 | 否 | 渠道默认发件人邮箱。 |
| `from_name` | `string` | 全局默认 | 否 | 渠道默认发件人名称。 |
| `max_attachment_bytes` | `int64` | `26214400`（25 MiB） | 否 | 触发下载链接降级的附件上限阈值。如调大 `WATCHPOST_MAX_ATTACHMENT_BYTES` 超过 25 MiB，请同步在渠道上显式设置此项。 |
| `timeout_seconds` | `int` | `30` | 否 | SMTP 连接与发送超时（秒）。 |

**错误分类**：临时 4xx SMTP 拒收与网络超时会自动指数退避重试；永久 5xx 拒收立即终态失败而不浪费重试。

::: tip 内网 / 本地企业 SMTP 中继
默认 `SSRFPolicy` 会拦截回环地址（`127.0.0.1`）与 RFC1918 内网 IP。如需通过企业内部 SMTP 中继发送，建议将中继域名加入 `WATCHPOST_WEBHOOK_ALLOWED_HOSTS`，或在受信内网环境中设置 `WATCHPOST_WEBHOOK_ALLOW_PRIVATE=true`。
:::

---

## 2. `resend` {#_2-resend}

流式发送 JSON + Base64 编码附件至 Resend Emails API（`POST https://api.resend.com/emails`）。

| 配置字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `api_key` | `string` | *(必填)* | **是** | Resend API 密钥（`re_...`），以 `Authorization: Bearer <api_key>` 发送。 |
| `endpoint` | `string` | `https://api.resend.com/emails` | 否 | 可选自定义接口地址。 |
| `from_address` | `string` | 全局默认 | 否 | 已验证的发件人邮箱。 |
| `from_name` | `string` | 全局默认 | 否 | 发件人显示名称。 |
| `max_attachment_bytes` | `int64` | `26214400` | 否 | 单渠道二进制附件大小上限。 |
| `timeout_seconds` | `int` | `30` | 否 | 响应头超时时间（流式正文受任务租约上下文约束）。 |

---

## 3. `sendgrid` {#_3-sendgrid}

流式发送 SendGrid v3 Mail Send JSON（`POST https://api.sendgrid.com/v3/mail/send`），完整封装 `personalizations`、`content` 与流式 Base64 `attachments`。

| 配置字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `api_key` | `string` | *(必填)* | **是** | SendGrid API 密钥（`SG....`），以 `Authorization: Bearer <api_key>` 发送。 |
| `endpoint` | `string` | `https://api.sendgrid.com/v3/mail/send` | 否 | 可选自定义接口地址。 |
| `from_address` | `string` | 全局默认 | 否 | 已验证的发件人邮箱。 |
| `from_name` | `string` | 全局默认 | 否 | 发件人显示名称。 |
| `max_attachment_bytes` | `int64` | `26214400` | 否 | 单渠道二进制附件大小上限。 |
| `timeout_seconds` | `int` | `30` | 否 | 响应头超时时间。 |

---

## 4. `mailgun` {#_4-mailgun}

以 HTTP Basic 认证（`api:<api_key>`）向 `<endpoint>/v3/<domain>/messages` 流式发送 `multipart/form-data`。

| 配置字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `api_key` | `string` | *(必填)* | **是** | Mailgun 私有 API 密钥。 |
| `domain` | `string` | *(必填)* | 否 | 已验证的 Mailgun 发信域名（例如 `mg.example.com`）。 |
| `endpoint` | `string` | `https://api.mailgun.net` | 否 | 欧盟区请设为 `https://api.eu.mailgun.net`。 |
| `from_address` | `string` | 全局默认 | 否 | 发件人邮箱。 |
| `from_name` | `string` | 全局默认 | 否 | 发件人显示名称。 |
| `max_attachment_bytes` | `int64` | `26214400` | 否 | 单渠道二进制附件大小上限。 |
| `timeout_seconds` | `int` | `30` | 否 | 响应头超时时间。 |

---

## 5. `http_mail` {#_5-http-mail}

通用 HTTP 邮件网关适配器，适用于企业内部邮件微服务或自建发信代理。发送标准 JSON 载荷（`from`、`to`、`cc`、`bcc`、`reply_to`、`subject`、`html`、`text` 与流式 Base64 `attachments: [{filename, content_type, content}]`）。

| 配置字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `endpoint` | `string` | *(必填)* | 否 | 目标 `http://` 或 `https://` 接口地址。 |
| `api_key` | `string` | `""` | **是** | 可选 Bearer 令牌（`Authorization: Bearer <api_key>`）。 |
| `auth_header_name` | `string` | `""` | 否 | 可选自定义鉴权头名称（例如 `X-Mail-API-Key`）。 |
| `auth_header_value` | `string` | `""` | **是** | `auth_header_name` 对应的值（加密存储）。 |
| `from_address` | `string` | 全局默认 | 否 | 发件人邮箱。 |
| `from_name` | `string` | 全局默认 | 否 | 发件人显示名称。 |
| `max_attachment_bytes` | `int64` | `26214400` | 否 | 单渠道二进制附件大小上限。 |
| `timeout_seconds` | `int` | `30` | 否 | 响应头超时时间。 |

## 实测 HTTP 邮件渠道 {#live-testing-http-email-drivers}

通过控制台或 API 测试 `resend`、`sendgrid`、`mailgun`、`http_mail` 时，传入 `test_recipient` 即可发起一次端到端真实发信验证：

```bash
curl -X POST "https://watchpost.example.com/api/v1/channels/<channel_id>/test" \
  -H "Authorization: Bearer <session_or_admin_token>" \
  -H "Content-Type: application/json" \
  -d '{"test_recipient": "ops@example.com"}'
```
