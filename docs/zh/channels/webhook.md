---
description: "Watchpost Webhook 渠道指南：4 种流式载荷模式、6 种鉴权方式（含 OAuth2 自动刷新与 HMAC-SHA256）及 Go / Node.js / Python 验签示例。"
---

# Webhook 渠道 {#webhook-channel}

<ChannelLogoStrip category="webhook" />

`webhook` 驱动（`internal/channels/webhook/driver.go`）提供受 SSRF 保护的认证 HTTP 回调能力，支持 4 种流式载荷模式，单次最高支持 `WATCHPOST_MAX_WEBHOOK_BYTES`（默认 `2 GiB`）。

为防止凭据或 HMAC 签名泄漏到非预期主机，`SSRFPolicy` **严格禁用自动 HTTP 重定向（`3xx`）**；遇到 `3xx` 响应会直接以永久错误失败并提示配置最终目标 URL。

## 渠道配置字段 {#channel-configuration}

| 字段 | 类型 | 默认值 | 加密 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| `url` | `string` | *(必填)* | 否 | 目标 `http://` 或 `https://` 接口地址。 |
| `method` | `string` | `POST` | 否 | `POST`、`PUT`、`PATCH`、`DELETE`、`GET` 或 `HEAD`。 |
| `headers` | `map<string, string>` | `{}` | 否 | 每次请求附带的静态自定义 HTTP 头。 |
| `timeout_seconds` | `int` | `30` | 否 | 响应头超时时间（流式正文传输不受固定总时长限制，由 Worker 租约上下文约束）。 |
| `auth_type` | `string` | `none` | 否 | `none`、`bearer`、`basic`、`header`、`hmac` 或 `oauth2`。 |
| `bearer_token` | `string` | `""` | **是** | `auth_type: "bearer"` 令牌（`Authorization: Bearer <token>`）。 |
| `basic_username` | `string` | `""` | 否 | `auth_type: "basic"` 用户名。 |
| `basic_password` | `string` | `""` | **是** | `auth_type: "basic"` 密码。 |
| `header_name` | `string` | `""` | 否 | `auth_type: "header"` 自定义头名（如 `X-API-Key`）。 |
| `header_value` | `string` | `""` | **是** | `auth_type: "header"` 自定义头值。 |
| `hmac_secret` | `string` | `""` | **是** | `auth_type: "hmac"` 共享签名密钥。 |
| `oauth2_token_url` | `string` | `""` | 否 | `auth_type: "oauth2"` 令牌接口（`grant_type=client_credentials`）。 |
| `oauth2_client_id` | `string` | `""` | 否 | OAuth2 Client ID。 |
| `oauth2_client_secret` | `string` | `""` | **是** | OAuth2 Client Secret。 |
| `oauth2_scopes` | `string` | `""` | 否 | 可选空格分隔的 OAuth2 Scopes。 |
| `oauth2_auth_style` | `string` | `basic` | 否 | `basic`（HTTP Basic 头）或 `body`（表单参数）。令牌内存缓存并在收到 `401 Unauthorized` 时自动刷新并重试 1 次。 |

## 标准外发请求头 {#standard-outbound-headers}

Watchpost 每次 Webhook 请求都会附带以下追踪与幂等头：

- `User-Agent: watchpost/<version>`
- `X-Watchpost-Delivery: <delivery_id>`
- `X-Watchpost-Attempt: <从 1 开始的尝试次数>`
- `Idempotency-Key: <delivery_id>`

开启 `auth_type: "hmac"` 时额外附加：

- `X-Watchpost-Timestamp: <unix_seconds>`
- `X-Watchpost-Signature: sha256=<hex_hmac_sha256>`

## 动作目标配置（`target_config`） {#action-target-configuration-target-config}

| 字段 | 类型 | 说明 |
| :--- | :--- | :--- |
| `payload_mode` | `string` | `envelope`（默认）、`json_template`、`raw_file`、`multipart` 或 `from_template`。 |
| `payload_template` | `string` | `json_template` 模式未绑定模板时的内联 Pongo2 JSON 模板。 |
| `url_override` | `string` | 单动作（或单次 `/ingest`、`/run`）覆盖目标 URL（仍受 `SSRFPolicy` 校验）。 |
| `attach_triggered_file` | `bool` | 默认 `true`。控制 `raw_file` 模式在未配显式 `attachment_rules` 时是否发送触发文件。 |
| `include_download_link` | `bool` | 在 `envelope` / `json_template` 模式下无 S3 阶段时设为 `true` 以自动签发内置 `/d/{token}` 下载链接。 |

## 四种载荷模式 {#four-payload-modes}

### 1. `envelope`（默认） {#_1-envelope-default}

发送版本化、自动脱敏的标准 JSON 事件信封（`Content-Type: application/json`）。所有**宿主机绝对路径**（`file.path`、`file.root`、`attachment.source_path`、`attachment.snapshot_path`）均被**严格剥离**，同时清晰暴露 `download_url` 与 `blob_sha256`：

```json
{
  "schema_version": 1,
  "event": "delivery.dispatched",
  "timestamp": "2026-03-15T09:05:02Z",
  "rule": {
    "id": "rul_01...",
    "name": "Nightly Exports",
    "trigger_kind": "file_change"
  },
  "action": {
    "id": "act_01...",
    "name": "Notify Downstream API"
  },
  "delivery": {
    "id": "dlv_01...",
    "attempt": 1
  },
  "file": {
    "relative_path": "2026/03/summary.csv",
    "name": "summary.csv",
    "stem": "summary",
    "ext": ".csv",
    "size": 1048576,
    "size_human": "1.0 MiB",
    "sha256": "e3b0c442...",
    "mod_time": "2026-03-15T09:04:55Z",
    "event": "created"
  },
  "download_url": "https://watchpost.example.com/d/wpd_...",
  "attachments": [
    {
      "source_name": "summary.csv",
      "delivered_name": "summary.csv",
      "size": 1048576,
      "sha256": "e3b0c442...",
      "blob_sha256": "e3b0c442...",
      "content_type": "text/csv; charset=utf-8",
      "download_url": "https://watchpost.example.com/d/wpd_..."
    }
  ],
  "variables": {
    "env": "production"
  }
}
```

### 2. `json_template` {#_2-json-template}

通过 Pongo2 渲染绑定的 `raw_json` 模板（或 `target_config.payload_template`），校验输出为合法 JSON 后以 `Content-Type: application/json` 投递。

### 3. `raw_file` {#_3-raw-file}

将首个非仅链接附件（或触发文件）直接从磁盘 `*os.File` 作为原始 HTTP 请求体流式发送，自动附带 MIME `Content-Type` 与精确 `Content-Length`，非常适合接收原始二进制流的下游接口。

### 4. `multipart` {#_4-multipart}

发送 `multipart/form-data`，包含：

- `payload` 表单字段（上述完整脱敏 JSON 信封）；
- 一个或多个 `files` 文件部分，以 64 KiB 缓冲区从 CAS 保险库流式输出。

未启用 HMAC 或 OAuth2 时通过 `io.Pipe` 零临时落盘直传；启用 `hmac` 或 `oauth2` 时会在 `<DataDir>/blobs/tmp/` 下做极短时磁盘缓冲（发送完毕立即删除），从而在零内存膨胀的前提下完成精确字节流 HMAC 签名或 OAuth2 401 重放。

---

## 校验 HMAC-SHA256 签名 {#verifying-hmac-sha256-signatures}

Watchpost 对 UTF-8 字符串 `"<X-Watchpost-Timestamp>."` 拼接 **HTTP 原始请求体字节流** 计算 HMAC-SHA256：

```text
signature = "sha256=" + hex(HMAC_SHA256(hmac_secret, timestamp + "." + raw_body))
```

接收端请务必使用恒定时间比对函数验签，并拒绝过期时间戳（例如偏差超过 5 分钟）以防重放攻击。

::: code-group

```go [Go]
package webhookverify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"strconv"
	"strings"
	"time"
)

func VerifyWatchpostSignature(secret, timestampHdr, sigHdr string, rawBody []byte, maxSkew time.Duration) bool {
	ts, err := strconv.ParseInt(strings.TrimSpace(timestampHdr), 10, 64)
	if err != nil {
		return false
	}
	if math.Abs(time.Since(time.Unix(ts, 0)).Seconds()) > maxSkew.Seconds() {
		return false
	}
	expectedHex := strings.TrimPrefix(strings.TrimSpace(sigHdr), "sha256=")
	gotSig, err := hex.DecodeString(expectedHex)
	if err != nil {
		return false
	}

	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestampHdr))
	_, _ = mac.Write([]byte("."))
	_, _ = mac.Write(rawBody)
	return hmac.Equal(gotSig, mac.Sum(nil))
}
```

```js [Node.js]
import crypto from "node:crypto";

export function verifyWatchpostSignature(secret, timestampHdr, sigHdr, rawBodyBuffer, maxSkewSeconds = 300) {
  const ts = Number.parseInt(String(timestampHdr ?? "").trim(), 10);
  if (!Number.isFinite(ts) || Math.abs(Math.floor(Date.now() / 1000) - ts) > maxSkewSeconds) {
    return false;
  }
  const provided = String(sigHdr ?? "").trim();
  if (!provided.startsWith("sha256=")) {
    return false;
  }

  const expected =
    "sha256=" +
    crypto
      .createHmac("sha256", secret)
      .update(`${ts}.`)
      .update(rawBodyBuffer)
      .digest("hex");

  const a = Buffer.from(provided, "utf8");
  const b = Buffer.from(expected, "utf8");
  return a.length === b.length && crypto.timingSafeEqual(a, b);
}
```

```python [Python]
import hashlib
import hmac
import time


def verify_watchpost_signature(
    secret: str,
    timestamp_hdr: str,
    sig_hdr: str,
    raw_body: bytes,
    max_skew_seconds: int = 300,
) -> bool:
    try:
        ts = int(timestamp_hdr.strip())
    except (ValueError, AttributeError):
        return False

    if abs(time.time() - ts) > max_skew_seconds:
        return False

    if not sig_hdr or not sig_hdr.startswith("sha256="):
        return False

    mac = hmac.new(secret.encode("utf-8"), digestmod=hashlib.sha256)
    mac.update(f"{ts}.".encode("utf-8"))
    mac.update(raw_body)
    expected = f"sha256={mac.hexdigest()}"
    return hmac.compare_digest(sig_hdr.strip(), expected)
```

:::
