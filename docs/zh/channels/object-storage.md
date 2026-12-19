---
description: "Watchpost S3 兼容对象存储渠道配置：支持 AWS S3、Cloudflare R2、MinIO、Backblaze B2 与 DigitalOcean Spaces，支持大文件分片上传与 SigV4 预签名链接。"
---

# 对象存储渠道（`s3`） {#object-storage-channel-s3}

<ChannelLogoStrip category="storage" />

`s3` 驱动（`internal/channels/storage/s3.go`）内置零外部依赖、纯 Go 实现的 **AWS Signature Version 4（`AWS4-HMAC-SHA256`）** 客户端，全面兼容 AWS S3、Cloudflare R2、MinIO、Backblaze B2、DigitalOcean Spaces 及各类 S3 兼容对象存储。

## 流式上传与两阶段编排 {#streaming-two-stage-behavior}

- **`<= 32 MiB`**：基于 CAS 制品 `*os.File` 与 `io.NewSectionReader`（64 KiB 哈希缓冲）执行单次 SigV4 签名 `PUT` 直传。
- **`> 32 MiB`**：自动切换 **S3 分片上传（Multipart Upload）**（`CreateMultipartUpload` &rarr; `UploadPart` &rarr; `CompleteMultipartUpload`），默认每片 **16 MiB**（超过 160 GiB 自动增大单片体积以确保不超过 10,000 片上限）。每个分片遇到临时 5xx/网络波动最多自动重试 3 次；不可恢复错误时自动调用 `AbortMultipartUpload` 清理残片，杜绝产生孤儿存储账单。
- **阶段 1 预签名链接注入**：每个对象上传完成后，Watchpost 自动签发纯 Go SigV4 预签名 GET 链接（或拼接 `public_base_url`），并原子注入同规则下所有阶段 2 邮件、IM 或 Webhook 动作的 `download_url`。

## 渠道配置字段 {#channel-configuration}

| 字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `bucket` | `string` | *(必填)* | 否 | 目标存储桶名称。 |
| `region` | `string` | *(必填)* | 否 | 桶所在地域（如 `us-east-1`、R2 填 `auto`、B2 填 `us-west-004` 等）。 |
| `access_key_id` | `string` | *(必填)* | **是** | S3 Access Key ID（静态加密存储）。 |
| `secret_access_key` | `string` | *(必填)* | **是** | S3 Secret Access Key（静态加密存储）。 |
| `session_token` | `string` | `""` | **是** | 可选临时 STS `X-Amz-Security-Token`。 |
| `endpoint` | `string` | *(AWS S3 默认)* | 否 | 自定义 S3 兼容端点（`https://...` 或 `http://...`）。标准 AWS S3 留空即可。 |
| `force_path_style` | `bool` | AWS `false` / 自定义 `true` | 否 | 使用 `<endpoint>/<bucket>/<key>` 而非 `<bucket>.<host>/<key>`。设置 `endpoint` 时自动默认为 `true`，除非显式设为 `false`。 |
| `prefix` | `string` | `""` | 否 | 统一对象路径前缀（例如 `watchpost/exports`）。 |
| `public_base_url` | `string` | `""` | 否 | 可选公网 / CDN 域名（例如 `https://files.example.com`）。配置后阶段 2 `download_url` 将输出 `<public_base_url>/<encoded_key>` 而非 SigV4 预签名链接。 |
| `presign_ttl_seconds` | `int` | `604800`（7 天） | 否 | 默认 SigV4 预签名链接有效期（秒，范围 `[60, 604800]`）。 |
| `storage_class` | `string` | `""` | 否 | 可选 `x-amz-storage-class` 存储类型（如 `STANDARD_IA`、`INTELLIGENT_TIERING`）。 |
| `acl` | `string` | `""` | 否 | 可选 `x-amz-acl` 预设权限（如 `private`）。若存储桶已禁用 ACL，请留空。 |
| `timeout_seconds` | `int` | `30` | 否 | 单次 HTTP 请求响应头超时（`HeadBucket` 连通测试固定 `20s`）。 |

## 动作目标配置（`target_config`） {#action-target-configuration-target-config}

| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `key_template` | `string` | 对象 Key 模板，支持 `{YYYY}`、`{YY}`、`{MM}`、`{DD}`、`{HH}`、`{mm}`、`{ss}`、`{YYYYMMDD}`、`{YYYY-MM-DD}`、`{file.name}`、`{file.stem}`、`{file.ext}` 与 Pongo2 表达式（`{{ vars.env }}`、`{{ attachment.delivered_name }}`）。 |
| `prefix_override` | `string` | 覆盖渠道级 `prefix`。 |
| `presign_ttl_seconds` | `int` | 覆盖单动作预签名有效期（`60`–`604800` 秒）。 |
| `storage_class` | `string` | 覆盖单动作存储类型。 |
| `acl` | `string` | 覆盖单动作 ACL。 |
| `metadata` | `map<string, string>` | 自定义 `x-amz-meta-*` 对象元数据（值支持 Pongo2 渲染）。 |
| `attach_triggered_file` | `bool` | 默认 `true`。设为 `false` 时仅上传显式 `attachment_rules` 或渲染后的模板正文。 |

---

## 常见云厂商配置示例 {#provider-examples}

::: code-group

```json [AWS S3]
{
  "bucket": "acme-artifacts-prod",
  "region": "us-east-1",
  "access_key_id": "AKIA...",
  "secret_access_key": "...",
  "prefix": "watchpost",
  "presign_ttl_seconds": 86400,
  "storage_class": "STANDARD_IA"
}
```

```json [Cloudflare R2]
{
  "bucket": "release-artifacts",
  "region": "auto",
  "endpoint": "https://<account_id>.r2.cloudflarestorage.com",
  "force_path_style": true,
  "access_key_id": "<r2_access_key_id>",
  "secret_access_key": "<r2_secret_access_key>",
  "public_base_url": "https://artifacts.example.com",
  "presign_ttl_seconds": 604800
}
```

```json [自托管 MinIO]
{
  "bucket": "reports",
  "region": "us-east-1",
  "endpoint": "https://minio.example.com:9000",
  "force_path_style": true,
  "access_key_id": "minioadmin",
  "secret_access_key": "change-me-strong-secret",
  "presign_ttl_seconds": 259200
}
```

```json [Backblaze B2]
{
  "bucket": "nightly-backups",
  "region": "us-west-004",
  "endpoint": "https://s3.us-west-004.backblazeb2.com",
  "force_path_style": true,
  "access_key_id": "<b2_key_id>",
  "secret_access_key": "<b2_application_key>",
  "presign_ttl_seconds": 604800
}
```

:::

::: tip 私有网络内的自托管 MinIO
如果 MinIO 解析为 RFC1918 内网 IP（例如局域网或 Docker 内部主机名 `minio`），Watchpost 默认的 `SSRFPolicy` 会拦截拨号。建议通过 `WATCHPOST_WEBHOOK_ALLOWED_HOSTS=minio.example.internal` 精确放行该主机名，或在隔离内网中启用 `WATCHPOST_WEBHOOK_ALLOW_PRIVATE=true`。
:::

## 测试 S3 渠道 {#testing-your-s3-channel}

点击 **测试渠道**（或调用 `POST /api/v1/channels/{id}/test`）会向目标存储桶发送一次 SigV4 签名 `HeadBucket` 请求。最小所需 IAM 权限为：`s3:ListBucket`（连通测试）、`s3:PutObject`、`s3:AbortMultipartUpload` 与 `s3:GetObject`（使预签名 GET 链接生效）。
