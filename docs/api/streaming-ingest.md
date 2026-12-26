---
description: "Push artifacts up to 2 GiB from CI/CD pipelines and scripts via POST /api/v1/rules/{id}/ingest with curl, GitHub Actions, GitLab CI, Python, and Go examples."
---

# HTTP Streaming Ingest

`POST /api/v1/rules/{id}/ingest` lets CI/CD pipelines, cron scripts, and application backends stream artifacts straight into Watchpost's CAS Blob Vault without mounting shared folders.

## Endpoint Contract

- **URL**: `POST /api/v1/rules/{id}/ingest`
- **Auth**: `Authorization: Bearer wpk_...` (recommended: `ingest_only: true`, `allowed_rule_ids: ["<rule_id>"]`, role `operator`)
- **Size Limit**: `WATCHPOST_MAX_INGEST_BYTES` (default `2 GiB`, enforced via `http.MaxBytesReader`)
- **Memory Usage**: `O(1)` (`64 KiB` streaming copy buffer directly to `<DataDir>/blobs/`)
- **Rule Precondition**: Target rule must be enabled and not auto-paused (otherwise `409 Conflict`).
- **Content Types**:
  - `multipart/form-data` (one or more files + optional form fields)
  - `application/octet-stream` (or any non-JSON binary content type) with `X-Filename` header (or `?filename=`)
  - *Note*: `application/json` is explicitly rejected with `400 Bad Request` (`use /run for JSON-only triggers`).

### Multipart Fields & Query Parameters

| Parameter | Where | Description |
| :--- | :--- | :--- |
| `file` / `files` | Multipart file part (repeatable) | One or more binary files streamed into CAS. Any part with a filename is accepted. |
| `variables` | Multipart field | JSON object string merged into `vars.*` template context (e.g. `'{"env":"prod"}'`). |
| `recipients` | Multipart field | JSON string array (`'["a@example.com"]'`) or comma-separated list overriding Email `to`. |
| `url_override` | Multipart field or query | Override Webhook destination URL for this run (still validated by `SSRFPolicy`). |
| `dry_run` | Multipart field or query | `true`/`1` to simulate rendering and routing without external sends. |
| `Idempotency-Key` | Header, query (`idempotency_key`), or multipart field | Safe retry deduplication key. |
| `X-Filename` | Header or query (`filename`) | Filename for raw `application/octet-stream` uploads (defaults to `artifact.bin`). |

### Response Shape (`200 OK`)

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

## Integration Recipes

### 1. `curl` (Multipart & Raw Binary Stream)

::: code-group

```bash [Multipart (Multiple Files + Variables)]
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/${RULE_ID}/ingest" \
  -H "Authorization: Bearer ${WATCHPOST_API_KEY}" \
  -H "Idempotency-Key: release-2026-03-15-v1.0.0" \
  -F "file=@./dist/release-notes.pdf" \
  -F "file=@./dist/checksums.txt" \
  -F 'variables={"env":"production","release":"v1.0.0"}' \
  -F "dry_run=false"
```

```bash [Raw Binary Stream (application/octet-stream, O(1) Client Memory)]
curl -fsS -X POST "https://watchpost.example.com/api/v1/rules/${RULE_ID}/ingest" \
  -H "Authorization: Bearer ${WATCHPOST_API_KEY}" \
  -H "Content-Type: application/octet-stream" \
  -H "X-Filename: nightly-backup-2026-03-15.tar.gz" \
  -H "Idempotency-Key: backup-2026-03-15" \
  --upload-file ./nightly-backup-2026-03-15.tar.gz
```

:::

### 2. GitHub Actions Workflow

Store `WATCHPOST_URL`, `WATCHPOST_RULE_ID`, and a rule-scoped `ingest_only` `WATCHPOST_API_KEY` in GitHub Actions Secrets:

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

### 3. GitLab CI Job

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

### 4. Python (Streaming `application/octet-stream` & Multipart)

```python
import json
import os
import requests

WATCHPOST_URL = os.environ["WATCHPOST_URL"]
RULE_ID = os.environ["WATCHPOST_RULE_ID"]
API_KEY = os.environ["WATCHPOST_API_KEY"]

# Example A: Multipart with metadata variables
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

# Example B: Zero-copy raw binary stream for multi-GB archives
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

### 5. Go (Streaming `io.Pipe` Multipart Client)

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

	client := &http.Client{Timeout: 0} // bounded by ctx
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


## Raw PUT and resumable sessions

Use a scoped bearer token over HTTPS. For a regular file above 16 MiB the CLI negotiates 8 MiB chunks; use stdin for a non-resumable stream. PATCH must match the durable offset and use application/offset+octet-stream. HEAD does not advance it. Complete validates an optional declared SHA-256 before issuing a share or enqueuing a rule; replaying completion returns the same result. Sessions expire after 24 hours idle. The protocol is inspired by tus offsets but is not a tus server.

```text
PUT /api/v1/rules/{id}/upload/{filename}
POST /api/v1/uploads            {rule_id | quick_share, filename, size, sha256?}
HEAD /api/v1/uploads/{id}        → Upload-Offset, Upload-Length
PATCH /api/v1/uploads/{id}       + Upload-Offset; max 8 MiB
POST /api/v1/uploads/{id}/complete
```
