---
description: "告别 25 MB 邮箱退信：了解 Watchpost 的两种安全下载路径——S3 两阶段预签名链接与内置 /d/{token} 断点续传下载保险库。"
---

# 安全下载与制品保险库 {#signed-downloads-download-vault}

通过邮件或聊天机器人直传几十 MB 甚至上 GB 的文件极易踩坑：SMTP 邮箱通常硬性拒绝 25 MiB 以上附件，群聊 Webhook 也有严格文件限制，且向多个收件人重复上传同一大文件会浪费大量带宽。

Watchpost 提供两种无缝衔接的安全下载方案——既可对接你自己的 S3 兼容对象存储，也可以零外部依赖直接使用内置下载保险库。

## 对比：S3 预签名链接 vs 内置 `/d/{token}` 下载保险库 {#comparison-s3-presigned-urls-vs-built-in-download-vault}

| 能力维度 | 阶段 1 S3 预签名链接 | 内置 `/d/{token}` 下载保险库 |
| :--- | :--- | :--- |
| 所需外部基础设施 | S3 兼容对象存储（AWS S3、R2、MinIO、B2） | 无需任何外部组件（直接从 `<DataDir>/blobs/` 流式输出） |
| 触发方式 | 规则同时包含 `s3` 与邮件/IM/Webhook 动作时自动生效 | Slack/飞书/钉钉默认启用、邮件超 `max_attachment_bytes` 自动降级，或显式设 `include_download_link: true` |
| 链接格式 | SigV4 预签名 GET 链接（或 `public_base_url/<key>`） | `<WATCHPOST_WEB_ORIGIN>/d/wpd_...` |
| 有效期范围 | `60s` 至 `604800s`（SigV4 最长 7 天，默认 7 天） | `WATCHPOST_SIGNED_DOWNLOAD_TTL`（默认 `168h` / 7 天） |
| HTTP Range 断点续传 | 由对象存储提供 | 内置 `http.ServeContent` 原生支持，且断点续传计数准确 |
| 下载次数限制 | 不适用 | 支持 `max_downloads` 限次（`0` 为有效期内不限次；v1.0 自动签发默认 `0`） |

## 路径一：两阶段 S3 预签名链接 {#path-1-two-stage-s3-presigned-urls}

当同一条规则同时包含 `s3` 渠道动作和一个或多个邮件、IM、Webhook 动作时：

1. Watchpost 将 S3 投递标记为 **阶段 1（`pending`）**，将所有通知投递标记为 **阶段 2（`staged`）** 并通过 `depends_on_id` 关联。
2. 完成对象上传后（`<= 32 MiB` 单次 PUT，`> 32 MiB` 自动 16 MiB 分片上传），S3 驱动生成以下二选一链接：
   - 纯 Go 计算的 **AWS Signature Version 4 预签名 GET URL**（`X-Amz-Algorithm=AWS4-HMAC-SHA256`，`X-Amz-Expires` 限制在 `[60s, 604800s]`），或
   - 配置 `public_base_url` 后的自定义域名/CDN 公开链接（`<public_base_url>/<encoded_object_key>`，非常适合 Cloudflare R2 自定义域名）。
3. Watchpost 将所有附件的 `download_url` 原子写入阶段 2 投递记录，并将其翻转为 `pending`。
4. 阶段 2 模板即可拿到 `{{ download_url }}` 与每个附件的 `{{ att.download_url }}`，IM 卡片也会自动渲染原生下载按钮。

## 路径二：内置 `/d/{token}` 下载保险库 {#path-2-built-in-d-token-download-vault}

当规则**未配置** S3 存储阶段时，只要满足以下任意条件，`internal/queue/planner.go` 就会在入队时自动签发加密随机令牌（`wpd_...`）：

- 动作显式设置了 `target_config.include_download_link: true`；
- 渠道驱动为 **`slack`**、**`feishu`** 或 **`dingtalk`**（原生 Webhook 不支持直接附带大文件），除非显式设置 `include_download_link: false`；
- 渠道分类为 **`email`** 且附件总字节数超过渠道 `max_attachment_bytes`（未单设时采用 `WATCHPOST_MAX_ATTACHMENT_BYTES`，默认 `25 MiB`；如需放宽超过 25 MiB 的上限，参阅 [配置参考](/zh/operations/configuration#payload-limits-cas-storage-mail-defaults)），除非显式设置 `include_download_link: false`。

::: warning 生产环境务必配置 `WATCHPOST_WEB_ORIGIN`
Watchpost 使用 `WATCHPOST_WEB_ORIGIN` 拼接完整下载链接（例如 `https://watchpost.example.com/d/wpd_...`）。通过 HTTP `/ingest` 推送且该值为空时，系统会尝试回退读取请求头中的 `Host` 与 `X-Forwarded-Proto`；但在目录监听（`file_change`）与定时采集（`schedule`）场景下，若未配置 `WATCHPOST_WEB_ORIGIN`，会生成相对路径 `/d/wpd_...`，导致外部邮件与群聊收件人无法直接点击。
:::

### 令牌存储与生命周期 {#token-storage-lifecycle}

- `signed_downloads` 索引表仅存储 `wpd_...` 原始令牌的 **SHA-256 哈希**（`token_hash`）。由于完整下载 URL 也会保存在 `deliveries.attachments_json` 与渲染后的通知正文中，在链接有效期内请妥善保护 `watchpost.sqlite3` 及其备份文件。
- 处于有效期内的下载链接会保护底层 CAS Blob 不因保留期到期被 GC 删除（在磁盘配额紧绷时也处于最后淘汰优先级）。
- 已过期或用尽 `max_downloads` 配额的链接统一返回 **`410 Gone`**（`application/problem+json`）。

### HTTP Range 断点续传与防误计数 {#http-range-resume-range-safe-counting}

`GET /d/{token}` 与 `HEAD /d/{token}` 直接基于只读 CAS Blob `*os.File` 通过 Go `http.ServeContent` 流式输出：

- 浏览器、`curl -C -` 与下载工具均可使用 `Range` 请求头无缝暂停与断点续传 GB 级文件（`206 Partial Content`）。
- `HEAD` 探测请求绝不计入 `download_count`。
- **Range 安全计数**：仅对完整 `GET` 请求或 `Range: bytes=0-...` 起始分片累计下载次数；后续分片续传（如 `Range: bytes=1048576-2097151`）绝不会在半路耗尽 `max_downloads=1` 限额。

### 安全加固响应头 {#hardened-download-response-headers}

每个 `/d/{token}` 与控制台附件下载响应均强制附带严格的浏览器沙箱头，防止上传的 HTML、SVG 或脚本在 Watchpost 域名下执行：

```http
Content-Type: <自动识别的 MIME 或 application/octet-stream>
Content-Disposition: attachment; filename="<ascii_safe>"; filename*=UTF-8''<url_encoded>
X-Content-Type-Options: nosniff
Content-Security-Policy: default-src 'none'; sandbox
Cache-Control: private, no-store
```

## 邮件大附件自动降级（`> 25 MiB`） {#automatic-email-attachment-fallback-25-mib}

当邮件渠道（`smtp`、`resend`、`sendgrid`、`mailgun` 或 `http_mail`）的附件总大小超过 `max_attachment_bytes`（默认 `25 MiB`）时：

1. 若存在可用下载链接（来自阶段 1 S3 或内置 `/d/{token}`），Watchpost 会**自动剥离超大二进制附件**，并在 600px HTML 邮件正文内自动插入美观的下载链接提示卡片（同时在 `text/plain` 正文末尾附上纯文本链接）。
2. 投递顺利完成并在回执中记录 `response_summary.degraded_to_links: true`——彻底告别 SMTP 退信。
3. 若显式设置了 `include_download_link: false` 且未配置 S3 链接，任务将直接报错失败（`ERR_ATTACHMENT_TOO_LARGE`）。

## 控制台安全下载（短时一次性票据） {#operator-console-downloads-short-lived-tickets}

已登录的控制台操作员在历史投递详情页下载仍保留的附件时，采用两步原生流式下载机制：

1. `POST /api/v1/deliveries/{id}/attachments/{index}/ticket` 签发一张 **60 秒有效** 的 HMAC-SHA256 签名票据，严格绑定 `(delivery_id, attachment_index, exp)`。
2. 浏览器直接跳转至 `GET /api/v1/deliveries/{id}/attachments/{index}/download?ticket=...` 原生流式下载，既避免在 URL 中暴露长期会话令牌，也不会把大文件读进浏览器 JS 内存。
3. API 客户端也可直接携带 `Authorization: Bearer ...` 请求该下载接口。

## 收件人页面

交付详情中选择有保留副本的文件。先预览，核对文件名和有效期后再签发。页面提供大小、SHA-256 和 UTC 失效时间，直接下载接口继续支持断点续传。链接本身就是凭证，不要发到公开工单。


## 受控交付链接

快速分享可接收一个或多个文件；multipart 支持先发送可选 JSON policy，再发送重复的 file 字段。管理列表只返回元数据，不返回可复用链接或口令哈希。有口令的分享需独立于操作者会话的短期 HttpOnly Cookie。单文件支持 Range；实时 ZIP 是不可续传的顺序流，消耗一次下载配额。对有次数上限的文件续传时须保留传输 Cookie。只有生效链接阻止制品回收，已过期且被回收的文件不能靠延期恢复。
