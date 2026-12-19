---
description: "Watchpost 12 种统一投递渠道总览：邮件（5）、即时通讯（5）、S3 对象存储与 Webhook 的核心能力、凭据加密、连通测试与备用渠道路由。"
---

# 渠道总览 {#channel-overview}

<ChannelLogoStrip category="all" />

无论投递目标是电子邮箱、团队群聊、对象存储桶还是下游 HTTP 接口，Watchpost 都通过统一的 `channels` 模型与 `ChannelDriver` 接口（`internal/channels/registry.go`）集中管理。

## 12 种流式发送驱动一览 {#_12-streaming-drivers-at-a-glance}

| 分类 | 驱动标识 | 流式与附件处理 | 原生下载链接支持 |
| :--- | :--- | :--- | :--- |
| **邮件（5）** | `smtp` | 流式 MIME 文件附件（`go-mail`） | 超过 `max_attachment_bytes` 自动降级为下载链接卡片 |
| | `sendgrid` | `io.Pipe` 流式 Base64 JSON（`64 KiB` 缓冲） | 超过 `max_attachment_bytes` 自动降级为下载链接卡片 |
| | `resend` | `io.Pipe` 流式 Base64 JSON（`64 KiB` 缓冲） | 超过 `max_attachment_bytes` 自动降级为下载链接卡片 |
| | `mailgun` | `io.Pipe` 流式 `multipart/form-data` | 超过 `max_attachment_bytes` 自动降级为下载链接卡片 |
| | `http_mail` | `io.Pipe` 流式 Base64 JSON + 自定义鉴权头 | 超过 `max_attachment_bytes` 自动降级为下载链接卡片 |
| **即时通讯（5）** | `slack` | Incoming Webhook 或 Web API（`chat.postMessage`） | Block Kit 主按钮挂载 `/d/{token}` 或 S3 链接 |
| | `feishu` | 自定义机器人 Webhook（v2 HMAC-SHA256 签名） | 飞书交互卡片主按钮挂载 `/d/{token}` 或 S3 链接 |
| | `dingtalk` | 自定义群机器人 Webhook（毫秒时间戳 + HMAC-SHA256） | ActionCard 按钮挂载 `/d/{token}` 或 S3 链接 |
| | `discord` | Webhook JSON 或 `io.Pipe` Multipart 文件直传（`upload_attachments`） | Rich Embed 标题与下载链接字段 |
| | `telegram` | Bot API `sendMessage`、`sendDocument`、原子 `sendMediaGroup` | 内联键盘 URL 按钮 / 说明链接 |
| **对象存储（1）** | `s3` | `<= 32 MiB` 单次 PUT、`> 32 MiB` 16 MiB 分片上传 | 自动生成 SigV4 预签名 GET 链接或 `public_base_url` |
| **Webhook（1）** | `webhook` | `envelope`、`json_template`、`raw_file`、`multipart`（`<= 2 GiB`） | 脱敏信封内自动附带 `download_url` 与 `blob_sha256` |

## 所有渠道共享的通用能力 {#shared-channel-capabilities}

### 静态凭据加密与全链路脱敏 {#secret-encryption-redaction-at-rest}

每个驱动都显式声明自身敏感字段 `SecretFields()`（如 `password`、`api_key`、`webhook_url`、`bot_token`、`secret_access_key`、`hmac_secret`、`oauth2_client_secret`）：

- 使用 32 字节主密钥（`WATCHPOST_MASTER_KEY` 或 `<DataDir>/.master.key`）通过 **AES-256-GCM**（`enc:v1:<base64>`）加密存储。
- 所有 API 响应与控制台表单一律掩码显示为 `********`；编辑渠道时保留 `********` 不变即可无损保留原密文。
- 冻结的投递计划快照绝不包含凭据，仅在发送尝试瞬间内存解密，严禁输出到日志或 `delivery_attempts`。

### 在线连通性测试（`POST /api/v1/channels/{id}/test`） {#live-connectivity-testing-post-api-v1-channels-id-test}

绑定规则前可随时对任意渠道执行真实连通性测试：

- **`smtp`**：真实拨号并校验 SMTP 认证（若提供 `test_recipient` 则发送真实测试邮件）。
- **`resend` / `sendgrid` / `mailgun` / `http_mail`**：校验配置；未填 `test_recipient` 时诚实返回 `live_tested: false` 而绝不虚假亮绿灯；传入 `test_recipient` 后即发送真实验证邮件。
- **`slack`**：Bot Token 模式调用 `auth.test`，Webhook 模式推送一条测试消息。
- **`feishu` / `dingtalk` / `discord`**：向目标 Webhook 发送连通性测试卡片。
- **`telegram`**：调用 `GET /bot<token>/getMe` 校验 Bot 凭据。
- **`s3`**：发起带 SigV4 签名的 `HeadBucket` 请求。
- **`webhook`**：发送带签名的 `event: "channel.test"` 探针请求。

### 滑动窗口限流 {#sliding-window-rate-limiting}

为任意渠道设置 `rate_limit_per_minute`（`> 0`）即可启用进程内每分钟滑动窗口限流。触发限流时返回可重试瞬时错误，既不污染渠道健康度，也让队列平滑退避重试。

### 备用渠道自动切换与健康度追踪 {#fallback-channel-routing-health-tracking}

- **健康度指标**：Watchpost 持续追踪每个渠道的 `consecutive_failures`、`last_success_at`、`last_failure_at`、`last_error_code` 与 `last_error_message`（`dry_run` 演练与本地限流退避不会拉低健康度）。
- **备用渠道（Fallback）**：在任意规则动作中可配置 `fallback_channel_id` 与 `retry_policy.fallback_after`（例如第 1–2 次尝试走主渠道 Resend，第 3 次起自动切到备用 SMTP）。
- **一键复制渠道**：`POST /api/v1/channels/{id}/duplicate` 可连同加密凭据一起克隆渠道（默认创建为停用、非默认状态），方便快速搭建备份或测试通道。

## 各渠道配置指南 {#driver-guides}

- [邮件渠道](/zh/channels/email) — `smtp`、`sendgrid`、`resend`、`mailgun`、`http_mail`
- [即时通讯渠道](/zh/channels/instant-messaging) — `slack`、`feishu`（飞书）、`dingtalk`（钉钉）、`discord`、`telegram`
- [对象存储（S3 兼容）](/zh/channels/object-storage) — AWS S3、Cloudflare R2、MinIO、Backblaze B2
- [Webhook 渠道](/zh/channels/webhook) — 4 种载荷模式、鉴权方式与 HMAC 验签示例
