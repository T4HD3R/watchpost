---
description: "从 CI/CD、脚本或业务服务通过 HTTP 流式推送制品至 Watchpost，提供 curl、GitHub Actions、GitLab CI、Python 与 Go 完整示例。"
---

# HTTP 流式推送指南 {#http-streaming-ingest}

`POST /api/v1/rules/{id}/ingest` 让 CI/CD 流水线、定时脚本与后端应用无需挂载共享目录，即可将高达数 GB 的构建产物直接流式推送进 Watchpost 的制品保险库并触发全渠道分发。

## 接口契约 {#endpoint-contract}

- **地址**：`POST /api/v1/rules/{id}/ingest`
- **认证**：`Authorization: Bearer wpk_...`（推荐配置 `ingest_only: true`、`allowed_rule_ids: ["<rule_id>"]`，角色 `operator`）
- **体积上限**：`WATCHPOST_MAX_INGEST_BYTES`（默认 `2 GiB`，通过 `http.MaxBytesReader` 严格限流）
- **内存占用**：`O(1)` 恒定低内存（`64 KiB` 流式拷贝缓冲直接落盘至 `<DataDir>/blobs/`）
- **规则前置条件**：目标规则必须处于启用且未被自动暂停状态（否则返回 `409 Conflict`）
- **请求体类型**：
  - `multipart/form-data`（支持同时上传多个文件及附加表单字段）
  - `application/octet-stream`（或任意非 JSON 二进制类型）配合 `X-Filename` 请求头（或 `?filename=`）
  - *注意*：`application/json` 会被明确拒绝并返回 `400 Bad Request`（纯 JSON 触发请改用 `/run`）

### Multipart 字段与查询参数 {#multipart-fields-query-parameters}

| 参数 | 位置 | 说明 |
| :--- | :--- | :--- |
| `file` / `files` | Multipart 文件项（可重复） | 一个或多个流式入库的二进制文件（任意带文件名的 part 均接受）。 |
| `variables` | Multipart 字段 | JSON 对象字符串，合并进入 `vars.*` 模板上下文（如 `'{"env":"prod"}'`）。 |
| `recipients` | Multipart 字段 | JSON 字符串数组（`'["a@example.com"]'`）或逗号分隔列表，动态覆盖邮件 `to` 收件人。 |
| `url_override` | Multipart 字段或查询参数 | 动态覆盖本次 Webhook 目标地址（仍受 `SSRFPolicy` 校验）。 |
| `dry_run` | Multipart 字段或查询参数 | `true` / `1` 开启模拟演练，不发起真实外发请求。 |
| `Idempotency-Key` | 请求头、查询参数（`idempotency_key`）或表单字段 | 幂等防重放键，保障 CI 重试绝不重复发送。 |
| `X-Filename` | 请求头或查询参数（`filename`） | `application/octet-stream` 原始流上传时的文件名（默认 `artifact.bin`）。 |

### 响应示例（`200 OK`） {#response-shape-200-ok}

```json
{
  "rule_id": "rul_01JEXAMPLE...",
  "deliveries_created": 2,
  "idempotent_replay": false,
  "deliveries": [
    {
      "id": "dlv_01JSTAGE1...",
      "status": "pending",
      "stage": 1,
      "channel_driver": "s3",
      "attachments": [
        {
          "source_name": "daily-report.pdf",
          "delivered_name": "daily-report.pdf",
          "blob_sha256": "9f86d081...",
          "size": 482910,
          "content_type": "application/pdf"
        }
      ]
    },
    {
      "id": "dlv_01JSTAGE2...",
      "status": "staged",
      "stage": 2,
      "channel_driver": "slack"
    }
  ]
}
```

---

## 常见客户端集成示例 {#integration-recipes}

### 1. `curl`（Multipart 表单与原始二进制流） {#_1-curl-multipart-raw-binary-stream}

::: code-group

```bash [Multipart（多文件 + 自定义变量）]
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/${RULE_ID}/ingest" \
  -H "Authorization: Bearer ${WATCHPOST_API_KEY}" \
  -H "Idempotency-Key: release-2026-03-15-v1.0.0" \
  -F "file=@./dist/release-notes.pdf" \
  -F "file=@./dist/checksums.txt" \
  -F 'variables={"env":"production","release":"v1.0.0"}' \
  -F "dry_run=false"
```

```bash [原始二进制流（application/octet-stream，客户端零内存膨胀）]
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/${RULE_ID}/ingest" \
  -H "Authorization: Bearer ${WATCHPOST_API_KEY}" \
  -H "Content-Type: application/octet-stream" \
  -H "X-Filename: nightly-backup-2026-03-15.tar.gz" \
  -H "Idempotency-Key: backup-2026-03-15" \
  --upload-file ./nightly-backup-2026-03-15.tar.gz
```

:::

### 2. GitHub Actions 工作流 {#_2-github-actions-workflow}

在仓库 Secrets 中配置 `WATCHPOST_URL`、`WATCHPOST_RULE_ID` 与规则级只写推送密钥 `WATCHPOST_API_KEY`：

```yaml
name: Deliver Release Bundle

on:
  release:
    types: [published]

jobs:
  deliver:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7

      - name: Build release archive
        run: tar -czf "app-${{ github.ref_name }}.tar.gz" dist/

      - name: Push artifact to Watchpost
        env:
          WATCHPOST_URL: ${{ secrets.WATCHPOST_URL }}
          WATCHPOST_RULE_ID: ${{ secrets.WATCHPOST_RULE_ID }}
          WATCHPOST_API_KEY: ${{ secrets.WATCHPOST_API_KEY }}
        run: |
          curl --fail-with-body --retry 3 --retry-delay 5 \
            -X POST "${WATCHPOST_URL}/api/v1/rules/${WATCHPOST_RULE_ID}/ingest" \
            -H "Authorization: Bearer ${WATCHPOST_API_KEY}" \
            -H "Idempotency-Key: gha-${{ github.run_id }}" \
            -F "file=@app-${{ github.ref_name }}.tar.gz" \
            -F "variables={\"tag\":\"${{ github.ref_name }}\",\"repo\":\"${{ github.repository }}\",\"sha\":\"${{ github.sha }}\"}"
```

### 3. GitLab CI 作业 {#_3-gitlab-ci-job}

```yaml
deliver_artifacts:
  stage: deploy
  image: curlimages/curl:8.12.1
  needs: ["build_package"]
  script:
    - |
      curl --fail-with-body --retry 3 \
        -X POST "${WATCHPOST_URL}/api/v1/rules/${WATCHPOST_RULE_ID}/ingest" \
        -H "Authorization: Bearer ${WATCHPOST_API_KEY}" \
        -H "Idempotency-Key: gitlab-${CI_PIPELINE_ID}-${CI_JOB_NAME}" \
        -F "file=@dist/report.pdf" \
        -F "variables={\"project\":\"${CI_PROJECT_PATH}\",\"ref\":\"${CI_COMMIT_REF_NAME}\"}"
```

### 4. Python（流式原始二进制与 Multipart） {#_4-python-streaming-application-octet-stream-multipart}

```python
import json
import os
import requests

WATCHPOST_URL = os.environ["WATCHPOST_URL"]
RULE_ID = os.environ["WATCHPOST_RULE_ID"]
API_KEY = os.environ["WATCHPOST_API_KEY"]

# 示例 A：Multipart 上传并附带模板变量
with open("dist/daily-report.pdf", "rb") as fh:
    resp = requests.post(
        f"{WATCHPOST_URL}/api/v1/rules/{RULE_ID}/ingest",
        headers={
            "Authorization": f"Bearer {API_KEY}",
            "Idempotency-Key": "report-2026-03-15",
        },
        files={"file": ("daily-report.pdf", fh, "application/pdf")},
        data={"variables": json.dumps({"env": "production", "region": "us-east"})},
        timeout=(10, 300),
    )
resp.raise_for_status()
print(resp.json())

# 示例 B：GB 级大归档零拷贝原始流直传
with open("dist/archive.tar.gz", "rb") as fh:
    resp = requests.post(
        f"{WATCHPOST_URL}/api/v1/rules/{RULE_ID}/ingest",
        headers={
            "Authorization": f"Bearer {API_KEY}",
            "Content-Type": "application/octet-stream",
            "X-Filename": "archive.tar.gz",
            "Idempotency-Key": "archive-2026-03-15",
        },
        data=fh,
        timeout=(10, 600),
    )
resp.raise_for_status()
print(resp.json())
```

### 5. Go（`io.Pipe` 流式 Multipart 客户端） {#_5-go-streaming-io-pipe-multipart-client}

```go
package main

import (
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func ingestFile(ctx context.Context, baseURL, ruleID, apiKey, filePath, idemKey string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	contentType := mw.FormDataContentType()

	go func() {
		var pipeErr error
		defer func() {
			if closeErr := mw.Close(); closeErr != nil && pipeErr == nil {
				pipeErr = closeErr
			}
			_ = pw.CloseWithError(pipeErr)
		}()
		_ = mw.WriteField("variables", `{"source":"go-worker"}`)
		part, err := mw.CreateFormFile("file", filepath.Base(filePath))
		if err != nil {
			pipeErr = err
			return
		}
		_, pipeErr = io.Copy(part, f)
	}()

	url := fmt.Sprintf("%s/api/v1/rules/%s/ingest", baseURL, ruleID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, pr)
	if err != nil {
		_ = pr.Close()
		return err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Idempotency-Key", idemKey)

	client := &http.Client{Timeout: 0} // 由 ctx 统一控制超时
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("ingest failed (HTTP %d): %s", resp.StatusCode, string(body))
	}
	fmt.Println(string(body))
	return nil
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := ingestFile(ctx, "https://watchpost.example.com", "rul_01...", "wpk_...", "./dist/report.pdf", "run-1"); err != nil {
		panic(err)
	}
}
```


## PUT 与分块续传会话

通过 HTTPS 使用受限令牌。对超过 16 MiB 的普通文件，CLI 自动协商 8 MiB 分块；stdin 流不能续传。PATCH 必须匹配已持久化偏移并使用 application/offset+octet-stream。HEAD 不改变状态。complete 会校验声明的 SHA-256，再签发分享或触发规则；重复 complete 返回同一结果。空闲会话 24 小时过期。该协议借鉴 tus 偏移设计，但不是完整 tus 服务。

```text
PUT /api/v1/rules/{id}/upload/{filename}
POST /api/v1/uploads            {rule_id | quick_share, filename, size, sha256?}
HEAD /api/v1/uploads/{id}        → Upload-Offset, Upload-Length
PATCH /api/v1/uploads/{id}       + Upload-Offset; max 8 MiB
POST /api/v1/uploads/{id}/complete
```
