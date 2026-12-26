---
description: "Configure Watchpost's SSRF-protected Webhook driver with 4 streaming payload modes (envelope, json_template, raw_file, multipart), OAuth2 auto-refresh, and HMAC-SHA256 verification examples."
---

# Webhook Channel

<ChannelLogoStrip category="webhook" />

The `webhook` driver (`internal/channels/webhook/driver.go`) delivers SSRF-protected, authenticated HTTP requests in four streaming payload modes up to `WATCHPOST_MAX_WEBHOOK_BYTES` (default `2 GiB`).

Automatic HTTP redirects (`3xx`) are **strictly disabled** by `SSRFPolicy` to prevent credentials or HMAC signatures from leaking to unintended hosts; any `3xx` response fails permanently with a clear message instructing you to configure the final URL.

## Channel Configuration

| Field | Type | Default | Secret? | Description |
| :--- | :--- | :--- | :--- | :--- |
| `url` | `string` | *(required)* | **Yes** | The whole endpoint is a credential, including its path and query. |
| `method` | `string` | `POST` | No | `POST`, `PUT`, `PATCH`, `DELETE`, `GET`, or `HEAD`. |
| `headers` | `map<string, string>` | `{}` | No | Static custom HTTP headers sent with every request. |
| `timeout_seconds` | `int` | `30` | No | Response header timeout (request body streams without fixed total timeout, bounded by worker lease context). |
| `auth_type` | `string` | `none` | No | `none`, `bearer`, `basic`, `header`, `hmac`, or `oauth2`. |
| `bearer_token` | `string` | `""` | **Yes** | Token for `auth_type: "bearer"` (`Authorization: Bearer <token>`). |
| `basic_username` | `string` | `""` | No | Username for `auth_type: "basic"`. |
| `basic_password` | `string` | `""` | **Yes** | Password for `auth_type: "basic"`. |
| `header_name` | `string` | `""` | No | Header name for `auth_type: "header"` (e.g. `X-API-Key`). |
| `header_value` | `string` | `""` | **Yes** | Header value for `auth_type: "header"`. |
| `hmac_secret` | `string` | `""` | **Yes** | Shared signing secret for `auth_type: "hmac"`. |
| `oauth2_token_url` | `string` | `""` | No | Token endpoint for `auth_type: "oauth2"` (`grant_type=client_credentials`). |
| `oauth2_client_id` | `string` | `""` | No | OAuth2 client ID. |
| `oauth2_client_secret` | `string` | `""` | **Yes** | OAuth2 client secret. |
| `oauth2_scopes` | `string` | `""` | No | Optional space-separated OAuth2 scopes. |
| `oauth2_auth_style` | `string` | `basic` | No | `basic` (HTTP Basic header) or `body` (form parameters). Tokens are cached in memory and automatically refreshed on `401 Unauthorized` (1 retry). |

## Standard Outbound Headers

Watchpost attaches these tracing and idempotency headers to every webhook request:

- `User-Agent: watchpost/<version>`
- `X-Watchpost-Delivery: <delivery_id>`
- `X-Watchpost-Attempt: <1-based attempt>`
- `Idempotency-Key: <delivery_id>`

When `auth_type: "hmac"` is enabled, Watchpost also sends:

- `X-Watchpost-Timestamp: <unix_seconds>`
- `X-Watchpost-Signature: sha256=<hex_hmac_sha256>`

## Action Target Configuration (`target_config`)

| Field | Type | Description |
| :--- | :--- | :--- |
| `payload_mode` | `string` | `envelope` (default), `json_template`, `raw_file`, `multipart`, or `from_template`. |
| `payload_template` | `string` | Inline Pongo2 JSON template for `json_template` mode (when no saved `raw_json` template is linked). |
| `url_override` | `string` | Per-action (or per-ingest/run) target URL override. Still subject to `SSRFPolicy`. |
| `attach_triggered_file` | `bool` | Default `true`. Controls whether `raw_file` mode uses the triggering file when no explicit `attachment_rules` are defined. |
| `include_download_link` | `bool` | Set `true` to mint built-in `/d/{token}` download URLs in `envelope` / `json_template` mode when no S3 stage is configured. |

## Four Payload Modes

### 1. `envelope` (Default)

Sends a versioned, sanitized JSON envelope (`Content-Type: application/json`). **Host filesystem absolute paths** (`file.path`, `file.root`, `attachment.source_path`, `attachment.snapshot_path`) are **strictly stripped**, while `download_url` and `blob_sha256` are exposed cleanly:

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

### 2. `json_template`

Renders a linked `raw_json` ContentTemplate (or `target_config.payload_template`) using Pongo2, validates that the result is valid JSON, and dispatches it with `Content-Type: application/json`.

### 3. `raw_file`

Streams the first non-`LinkOnly` attachment (or triggering file) directly from disk (`*os.File`) as the raw HTTP body with its detected `Content-Type` (or `application/octet-stream`) and exact `Content-Length`. Ideal for endpoints expecting raw binary uploads.

### 4. `multipart`

Sends `multipart/form-data` containing:
- A `payload` form field holding the exact JSON envelope above, and
- One or more `files` file parts streamed from CAS blobs with 64 KiB buffers.

Without HMAC or OAuth2, multipart streams directly over `io.Pipe` with zero temporary disk spooling. When `hmac` or `oauth2` is active, Watchpost spools the multipart body temporarily inside `<DataDir>/blobs/tmp/` (deleted immediately on completion) so it can stream-hash the exact wire bytes for `X-Watchpost-Signature` or replay on OAuth2 `401` token refresh without buffering in RAM.

---

## Verifying HMAC-SHA256 Signatures

Watchpost computes the signature over the UTF-8 string `"<X-Watchpost-Timestamp>."` concatenated with the **exact raw HTTP request body bytes**:

```text
signature = "sha256=" + hex(HMAC_SHA256(hmac_secret, timestamp + "." + raw_body))
```

Always verify the signature in constant time and reject stale timestamps (for example older than 5 minutes) to prevent replay attacks.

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
