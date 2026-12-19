---
description: "Configure Watchpost's pure-Go SigV4 S3 object storage driver for AWS S3, Cloudflare R2, MinIO, Backblaze B2, and DigitalOcean Spaces with multipart uploads and presigned URLs."
---

# Object Storage Channel (`s3`)

<ChannelLogoStrip category="storage" />

The `s3` driver (`internal/channels/storage/s3.go`) is a zero-dependency, pure-Go **AWS Signature Version 4 (`AWS4-HMAC-SHA256`)** client compatible with AWS S3, Cloudflare R2, MinIO, Backblaze B2, DigitalOcean Spaces, and other S3-compatible object stores.

## Streaming & Two-Stage Behavior

- **`<= 32 MiB`**: Uploads via a single SigV4-signed `PUT` streaming directly from the CAS blob `*os.File` via `io.NewSectionReader` (64 KiB hash buffer).
- **`> 32 MiB`**: Automatically switches to **S3 Multipart Upload** (`CreateMultipartUpload` &rarr; `UploadPart` &rarr; `CompleteMultipartUpload`) with **16 MiB parts** (auto-scaled above 160 GiB so part count never exceeds S3's 10,000-part limit). Each part retries transient 5xx/network errors up to 3 times; unrecoverable failures automatically invoke `AbortMultipartUpload` so orphaned parts never accumulate billing charges.
- **Stage 1 Presigned URLs**: After every uploaded object, Watchpost mints a pure-Go SigV4 presigned `GET` URL (or uses `public_base_url` when configured) and atomically injects `download_url` into any Stage 2 Email, IM, or Webhook actions in the same rule.

## Channel Configuration

| Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `bucket` | `string` | *(required)* | No | Target bucket name. |
| `region` | `string` | *(required)* | No | Bucket region (`us-east-1`, `auto` for R2, `us-west-004` for B2, etc.). |
| `access_key_id` | `string` | *(required)* | **Yes** | S3 Access Key ID (encrypted at rest). |
| `secret_access_key` | `string` | *(required)* | **Yes** | S3 Secret Access Key (encrypted at rest). |
| `session_token` | `string` | `""` | **Yes** | Optional temporary STS `X-Amz-Security-Token`. |
| `endpoint` | `string` | *(AWS S3 default)* | No | Custom S3-compatible endpoint (`https://...` or `http://...`). Omit for standard AWS S3. |
| `force_path_style` | `bool` | `false` (AWS) / `true` (custom endpoint) | No | Use `<endpoint>/<bucket>/<key>` instead of `<bucket>.<host>/<key>`. Automatically defaults to `true` when `endpoint` is set unless explicitly set to `false`. |
| `prefix` | `string` | `""` | No | Default object key prefix prepended to every upload (e.g. `watchpost/exports`). |
| `public_base_url` | `string` | `""` | No | Optional public/CDN base URL (e.g. `https://files.example.com`). When set, Stage 2 `download_url` uses `<public_base_url>/<encoded_key>` instead of a SigV4 presigned URL. |
| `presign_ttl_seconds` | `int` | `604800` (7 days) | No | Default SigV4 presigned GET URL expiry in seconds (clamped to `[60, 604800]`). |
| `storage_class` | `string` | `""` | No | Optional `x-amz-storage-class` header (e.g. `STANDARD_IA`, `INTELLIGENT_TIERING`). |
| `acl` | `string` | `""` | No | Optional canned `x-amz-acl` header (e.g. `private`, `bucket-owner-full-control`). Leave empty on buckets with Object Ownership / ACLs disabled. |
| `timeout_seconds` | `int` | `30` | No | Response header timeout per HTTP call (`20s` for `HeadBucket` connectivity test). |

## Action Target Configuration (`target_config`)

| Field | Type | Description |
| :--- | :--- | :--- |
| `key_template` | `string` | Object key template supporting `{YYYY}`, `{YY}`, `{MM}`, `{DD}`, `{HH}`, `{mm}`, `{ss}`, `{YYYYMMDD}`, `{YYYY-MM-DD}`, `{file.name}`, `{file.stem}`, `{file.ext}`, and Pongo2 expressions (`{{ vars.env }}`, `{{ attachment.delivered_name }}`). |
| `prefix_override` | `string` | Overrides channel `prefix` for this action. |
| `presign_ttl_seconds` | `int` | Per-action SigV4 presigned URL expiry override (`60`–`604800`). |
| `storage_class` | `string` | Per-action `x-amz-storage-class` override. |
| `acl` | `string` | Per-action `x-amz-acl` override. |
| `metadata` | `map<string, string>` | Custom `x-amz-meta-*` object headers (values are rendered through Pongo2). |
| `attach_triggered_file` | `bool` | Default `true`. Set `false` if uploading only explicit `attachment_rules` or rendered template text. |

---

## Provider Examples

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

```json [Self-Hosted MinIO]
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

::: tip Self-Hosted MinIO on a Private Network
If your MinIO instance resolves to an RFC1918 private IP (for example on a private LAN or Docker network hostname `minio`), Watchpost's default `SSRFPolicy` will block the dial. Allowlist the exact MinIO host via `WATCHPOST_WEBHOOK_ALLOWED_HOSTS=minio.example.internal` (recommended) or enable `WATCHPOST_WEBHOOK_ALLOW_PRIVATE=true` in isolated internal clusters.
:::

## Testing Your S3 Channel

Clicking **Test Channel** (or calling `POST /api/v1/channels/{id}/test`) executes a SigV4-signed `HeadBucket` request against the configured bucket and returns HTTP status, bucket, and region on success. Your IAM policy should grant `s3:ListBucket` (for `HeadBucket`), `s3:PutObject`, `s3:AbortMultipartUpload`, and `s3:GetObject` (so presigned GET URLs are authorized to read the uploaded object).
