package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/app"
	"github.com/T4HD3R/watchpost/internal/config"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

type gatewayClock struct {
	t time.Time
}

func (c gatewayClock) Now() time.Time { return c.t }

func TestV1GatewayEndToEndSuite(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clk := gatewayClock{t: now}

	watchDir := t.TempDir()
	dataDir := t.TempDir()

	// Mock external endpoints: S3 (single + multipart), Feishu, SendGrid, Webhook.
	var mu sync.Mutex
	var s3SinglePuts int
	var s3MultipartInit int
	var s3MultipartParts int
	var s3MultipartComplete int
	var s3MultipartTotalBytes int64
	var s3FailNext atomic.Bool

	var lastFeishuBody map[string]any
	var lastSendGridBody map[string]any
	var sendGridHits atomic.Int32
	var lastWebhookBody map[string]any
	var webhookHits atomic.Int32

	mockSink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/s3/"):
			if s3FailNext.Load() {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`<Error><Code>AccessDenied</Code></Error>`))
				return
			}
			q := r.URL.Query()
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusOK)
				return
			}
			if r.Method == http.MethodPost && q.Has("uploads") {
				mu.Lock()
				s3MultipartInit++
				mu.Unlock()
				w.Header().Set("Content-Type", "application/xml")
				_, _ = w.Write([]byte(`<InitiateMultipartUploadResult><UploadId>up_test_123</UploadId></InitiateMultipartUploadResult>`))
				return
			}
			if r.Method == http.MethodPut && q.Get("uploadId") != "" {
				n, _ := io.Copy(io.Discard, r.Body)
				mu.Lock()
				s3MultipartParts++
				s3MultipartTotalBytes += n
				partNum := q.Get("partNumber")
				mu.Unlock()
				w.Header().Set("ETag", fmt.Sprintf(`"etag-part-%s"`, partNum))
				w.WriteHeader(http.StatusOK)
				return
			}
			if r.Method == http.MethodPost && q.Get("uploadId") != "" {
				_, _ = io.Copy(io.Discard, r.Body)
				mu.Lock()
				s3MultipartComplete++
				mu.Unlock()
				w.Header().Set("Content-Type", "application/xml")
				_, _ = w.Write([]byte(`<CompleteMultipartUploadResult><ETag>"etag-multipart-final"</ETag></CompleteMultipartUploadResult>`))
				return
			}
			if r.Method == http.MethodPut {
				_, _ = io.Copy(io.Discard, r.Body)
				mu.Lock()
				s3SinglePuts++
				mu.Unlock()
				w.Header().Set("ETag", `"etag-single-1"`)
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusOK)

		case r.URL.Path == "/feishu":
			raw, _ := io.ReadAll(r.Body)
			var obj map[string]any
			_ = json.Unmarshal(raw, &obj)
			mu.Lock()
			lastFeishuBody = obj
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))

		case r.URL.Path == "/sendgrid":
			raw, _ := io.ReadAll(r.Body)
			var obj map[string]any
			_ = json.Unmarshal(raw, &obj)
			mu.Lock()
			lastSendGridBody = obj
			mu.Unlock()
			sendGridHits.Add(1)
			w.Header().Set("X-Message-Id", "sg-msg-1")
			w.WriteHeader(http.StatusAccepted)

		case r.URL.Path == "/webhook":
			raw, _ := io.ReadAll(r.Body)
			var obj map[string]any
			_ = json.Unmarshal(raw, &obj)
			mu.Lock()
			lastWebhookBody = obj
			mu.Unlock()
			webhookHits.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockSink.Close()

	cfg := config.Default()
	cfg.DataDir = dataDir
	cfg.WatchRoots = []string{watchDir}
	cfg.WebhookAllowPrivate = true
	cfg.WebOrigin = "http://watchpost.test"

	application, err := app.Build(ctx, app.BuildOptions{Config: cfg, Clock: clk})
	if err != nil {
		t.Fatalf("app.Build: %v", err)
	}
	defer func() { _ = application.Store.Close() }()

	apiSrv := httptest.NewServer(application.API.Handler())
	defer apiSrv.Close()

	// 1. Unauthenticated /api/v1/meta strictly omits watch_roots, sandbox_unrestricted, and environment.
	unauthMeta := doJSON(t, apiSrv.URL+"/api/v1/meta", http.MethodGet, "", nil)
	if unauthMeta.StatusCode != http.StatusOK {
		t.Fatalf("unauth /meta failed: %d %s", unauthMeta.StatusCode, unauthMeta.Body)
	}
	for _, hiddenKey := range []string{"watch_roots", "sandbox_unrestricted", "environment"} {
		if _, exists := unauthMeta.JSON[hiddenKey]; exists {
			t.Fatalf("unauthenticated /meta leaked %q: %s", hiddenKey, unauthMeta.Body)
		}
	}
	if strings.Contains(unauthMeta.Body, watchDir) || strings.Contains(unauthMeta.Body, dataDir) {
		t.Fatalf("unauthenticated /meta leaked host path: %s", unauthMeta.Body)
	}
	if unauthMeta.JSON["version"] == "" {
		t.Fatalf("unauthenticated /meta missing version")
	}

	// Setup admin user.
	setupRes := doJSON(t, apiSrv.URL+"/api/v1/auth/setup", http.MethodPost, "", map[string]any{
		"username": "admin",
		"email":    "admin@example.com",
		"password": "SuperSecurePassword123!",
	})
	if setupRes.StatusCode != http.StatusOK {
		t.Fatalf("setup failed: %d %s", setupRes.StatusCode, setupRes.Body)
	}
	adminToken := setupRes.JSON["token"].(string)
	t.Run("gitops and operations", func(t *testing.T) { verifyGitOps(t, ctx, apiSrv.URL, adminToken, watchDir) })
	t.Run("resumable upload", func(t *testing.T) { verifyResumable(t, ctx, apiSrv.URL, adminToken) })
	t.Run("share lifecycle", func(t *testing.T) { verifyShareLifecycle(t, ctx, apiSrv.URL, adminToken) })

	// Authenticated /api/v1/meta exposes environment, sandbox_unrestricted, and watch_roots.
	authMeta := doJSON(t, apiSrv.URL+"/api/v1/meta", http.MethodGet, adminToken, nil)
	if authMeta.StatusCode != http.StatusOK {
		t.Fatalf("auth /meta failed: %d %s", authMeta.StatusCode, authMeta.Body)
	}
	if authMeta.JSON["environment"] != "development" {
		t.Fatalf("expected authenticated /meta environment='development', got %s", authMeta.Body)
	}
	if roots, ok := authMeta.JSON["watch_roots"].([]any); !ok || len(roots) == 0 {
		t.Fatalf("expected authenticated /meta to expose watch_roots, got %s", authMeta.Body)
	}

	// Structured APIError test: invalid channel config returns code + params.field + errors[0].location.
	badCh := doJSON(t, apiSrv.URL+"/api/v1/channels", http.MethodPost, adminToken, map[string]any{
		"name":   "Bad S3",
		"driver": "s3",
		"config": map[string]any{"region": "us-east-1"},
	})
	if badCh.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid S3 config, got %d %s", badCh.StatusCode, badCh.Body)
	}
	if badCh.JSON["code"] != domain.ErrCodeValidation {
		t.Fatalf("expected structured code=%s, got %s", domain.ErrCodeValidation, badCh.Body)
	}
	paramsMap, _ := badCh.JSON["params"].(map[string]any)
	if paramsMap["field"] != "bucket" {
		t.Fatalf("expected params.field=bucket, got %s", badCh.Body)
	}

	// Create WatchSource + sample files for preview-match.
	wsRes := doJSON(t, apiSrv.URL+"/api/v1/watch-sources", http.MethodPost, adminToken, map[string]any{
		"name":      "Reports",
		"path":      watchDir,
		"recursive": true,
		"enabled":   true,
	})
	if wsRes.StatusCode != http.StatusOK {
		t.Fatalf("create watch source failed: %d %s", wsRes.StatusCode, wsRes.Body)
	}
	wsID := wsRes.JSON["id"].(string)

	subDir := filepath.Join(watchDir, "daily")
	if err := os.MkdirAll(subDir, 0o750); err != nil {
		t.Fatal(err)
	}
	sampleCSV := filepath.Join(subDir, "sales.csv")
	if err := os.WriteFile(sampleCSV, []byte("id,amount\n1,42.50\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(watchDir, "ignore.txt"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. Live Disk Match Preview (POST /api/v1/watch-sources/preview-match).
	prevRes := doJSON(t, apiSrv.URL+"/api/v1/watch-sources/preview-match", http.MethodPost, adminToken, map[string]any{
		"watch_source_id": wsID,
		"path_pattern":    "**/*.csv",
	})
	if prevRes.StatusCode != http.StatusOK {
		t.Fatalf("preview-match failed: %d %s", prevRes.StatusCode, prevRes.Body)
	}
	if int(prevRes.JSON["total_matched"].(float64)) != 1 {
		t.Fatalf("expected 1 matched CSV, got %s", prevRes.Body)
	}

	// Date placeholder expansion in preview-match for include_globs, exclude_globs, and path_pattern.
	datedDir := filepath.Join(watchDir, "2026", "12", "12")
	if err := os.MkdirAll(datedDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(datedDir, "report_20261212.csv"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(datedDir, "skip_20261211.csv"), []byte("skip"), 0o600); err != nil {
		t.Fatal(err)
	}
	datedPrev := doJSON(t, apiSrv.URL+"/api/v1/watch-sources/preview-match", http.MethodPost, adminToken, map[string]any{
		"watch_source_id": wsID,
		"include_globs":   []string{"{YYYY}/{MM}/{DD}/*.csv"},
		"exclude_globs":   []string{"*_{date-1:%Y%m%d}.csv"},
		"path_pattern":    "{YYYY}/{MM}/{DD}/report_{date:%Y%m%d}.csv",
		"timezone":        "UTC",
	})
	if datedPrev.StatusCode != http.StatusOK {
		t.Fatalf("dated preview-match failed: %d %s", datedPrev.StatusCode, datedPrev.Body)
	}
	if int(datedPrev.JSON["total_matched"].(float64)) != 1 {
		t.Fatalf("expected 1 date-expanded file match, got %s", datedPrev.Body)
	}
	matchedFiles := datedPrev.JSON["files"].([]any)
	if matchedFiles[0].(map[string]any)["relative_path"] != "2026/12/12/report_20261212.csv" {
		t.Fatalf("unexpected date-expanded matched file: %s", datedPrev.Body)
	}

	// Create Channels: S3, Feishu, SendGrid (normal + low-cap for degradation test), Webhook.
	createCh := func(name, driver string, cfgMap map[string]any) string {
		res := doJSON(t, apiSrv.URL+"/api/v1/channels", http.MethodPost, adminToken, map[string]any{
			"name":    name,
			"driver":  driver,
			"enabled": true,
			"config":  cfgMap,
		})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("create channel %s failed: %d %s", name, res.StatusCode, res.Body)
		}
		return res.JSON["id"].(string)
	}

	s3ChID := createCh("Archive S3", "s3", map[string]any{
		"endpoint":          mockSink.URL + "/s3",
		"bucket":            "artifacts",
		"region":            "us-east-1",
		"access_key_id":     "AKIA_TEST",
		"secret_access_key": "SECRET_TEST",
		"force_path_style":  true,
	})
	feishuChID := createCh("Ops Feishu", "feishu", map[string]any{
		"webhook_url": mockSink.URL + "/feishu",
	})
	sgChID := createCh("SendGrid Normal", "sendgrid", map[string]any{
		"endpoint":     mockSink.URL + "/sendgrid",
		"api_key":      "SG.test-key",
		"from_address": "bot@example.com",
		"from_name":    "Watchpost",
	})
	sgLowCapChID := createCh("SendGrid LowCap", "sendgrid", map[string]any{
		"endpoint":             mockSink.URL + "/sendgrid",
		"api_key":              "SG.test-key",
		"from_address":         "bot@example.com",
		"max_attachment_bytes": 10, // force >limit link degradation on tiny test files
	})
	whChID := createCh("ERP Webhook", "webhook", map[string]any{
		"url": mockSink.URL + "/webhook",
	})

	// 3. Honest SendGrid Test(): without test_recipient -> live_tested=false (health stays empty); with test_recipient -> live_tested=true.
	sgTestNoRcpt := doJSON(t, apiSrv.URL+"/api/v1/channels/"+sgChID+"/test", http.MethodPost, adminToken, map[string]any{})
	if sgTestNoRcpt.StatusCode != http.StatusOK {
		t.Fatalf("sendgrid test without recipient failed: %d %s", sgTestNoRcpt.StatusCode, sgTestNoRcpt.Body)
	}
	detailNoRcpt := sgTestNoRcpt.JSON["detail"].(map[string]any)
	if detailNoRcpt["live_tested"].(bool) {
		t.Fatalf("expected live_tested=false when test_recipient is omitted")
	}
	chAfterNoRcpt, _ := application.Store.GetChannel(ctx, sgChID)
	if chAfterNoRcpt.LastSuccessAt != nil {
		t.Fatalf("channel LastSuccessAt must NOT be set when live_tested=false")
	}

	sgTestLive := doJSON(t, apiSrv.URL+"/api/v1/channels/"+sgChID+"/test", http.MethodPost, adminToken, map[string]any{
		"test_recipient": "qa@example.com",
	})
	if sgTestLive.StatusCode != http.StatusOK {
		t.Fatalf("sendgrid live test failed: %d %s", sgTestLive.StatusCode, sgTestLive.Body)
	}
	if !sgTestLive.JSON["detail"].(map[string]any)["live_tested"].(bool) {
		t.Fatalf("expected live_tested=true when test_recipient is provided")
	}
	chAfterLive, _ := application.Store.GetChannel(ctx, sgChID)
	if chAfterLive.LastSuccessAt == nil {
		t.Fatalf("channel LastSuccessAt should be set after live_tested=true")
	}

	// 4. Two-Stage Store -> Notify (S3 -> Feishu + SendGrid Normal + SendGrid LowCap + Webhook).
	twoStageRule := doJSON(t, apiSrv.URL+"/api/v1/rules", http.MethodPost, adminToken, map[string]any{
		"name":            "Two-Stage Artifact Pipeline",
		"enabled":         true,
		"trigger_kind":    "manual",
		"watch_source_id": wsID,
		"actions": []map[string]any{
			{
				"name": "Upload S3", "enabled": true, "channel_id": s3ChID,
				"target_config": map[string]any{"key_template": "{YYYY}/{MM}/{DD}/{{ file.name }}"},
			},
			{
				"name": "Notify Feishu", "enabled": true, "channel_id": feishuChID,
				"target_config": map[string]any{"format_mode": "structured", "tone": "success"},
			},
			{
				"name": "Email Normal", "enabled": true, "channel_id": sgChID,
				"target_config": map[string]any{
					"to":       []string{"alice@example.com"},
					"cc":       []string{"bob@example.com"},
					"bcc":      []string{"audit@example.com"},
					"reply_to": "reply@example.com",
				},
			},
			{
				"name": "Email Oversized Degraded", "enabled": true, "channel_id": sgLowCapChID,
				"target_config": map[string]any{
					"to": []string{"bigfile@example.com"},
				},
			},
			{
				"name": "ERP Webhook", "enabled": true, "channel_id": whChID,
				"target_config": map[string]any{"payload_mode": "envelope"},
			},
		},
	})
	if twoStageRule.StatusCode != http.StatusOK {
		t.Fatalf("create two-stage rule failed: %d %s", twoStageRule.StatusCode, twoStageRule.Body)
	}
	twoStageRuleID := twoStageRule.JSON["id"].(string)

	runTwoStage := doJSON(t, apiSrv.URL+"/api/v1/rules/"+twoStageRuleID+"/run", http.MethodPost, adminToken, map[string]any{
		"source_path": sampleCSV,
	})
	if runTwoStage.StatusCode != http.StatusOK {
		t.Fatalf("run two-stage rule failed: %d %s", runTwoStage.StatusCode, runTwoStage.Body)
	}

	// Stage 1: only S3 is pending; the 4 notification actions are staged.
	n1, err := application.Worker.ProcessOnce(ctx)
	if err != nil || n1 != 1 {
		t.Fatalf("expected Stage 1 to process 1 S3 delivery, got n=%d err=%v", n1, err)
	}
	// Stage 2: all 4 notifications released with S3 Presigned GET URL injected!
	n2, err := application.Worker.ProcessOnce(ctx)
	if err != nil || n2 != 4 {
		t.Fatalf("expected Stage 2 to process 4 notification deliveries, got n=%d err=%v", n2, err)
	}

	// Verify Feishu received native Download button with X-Amz-Signature presigned URL.
	mu.Lock()
	fsJSON, _ := json.Marshal(lastFeishuBody)
	whJSON, _ := json.Marshal(lastWebhookBody)
	sgPayload := lastSendGridBody
	mu.Unlock()

	if !strings.Contains(string(fsJSON), "X-Amz-Signature=") || !strings.Contains(string(fsJSON), "Download sales.csv") {
		t.Fatalf("expected Feishu card to include S3 presigned download button, got: %s", string(fsJSON))
	}

	// Verify Webhook envelope stripped host paths (no watchDir or dataDir) and emitted download_url!
	if strings.Contains(string(whJSON), watchDir) || strings.Contains(string(whJSON), dataDir) {
		t.Fatalf("webhook envelope leaked host absolute path: %s", string(whJSON))
	}
	if !strings.Contains(string(whJSON), "X-Amz-Signature=") {
		t.Fatalf("webhook envelope missing S3 download_url: %s", string(whJSON))
	}

	// Verify SendGrid LowCap degraded to link-only callout (no attachments array, link in content).
	sgBytes, _ := json.Marshal(sgPayload)
	if strings.Contains(string(sgBytes), `"attachments":[`) {
		t.Fatalf("expected oversized SendGrid email to degrade to download-link callout without attachments: %s", string(sgBytes))
	}
	if !strings.Contains(string(sgBytes), "X-Amz-Signature=") {
		t.Fatalf("expected degraded SendGrid email body to include presigned download link: %s", string(sgBytes))
	}

	// Verify SendGrid Normal with small attachment includes cc, bcc, reply_to, and base64 attachment!
	sgOnlyRule := doJSON(t, apiSrv.URL+"/api/v1/rules", http.MethodPost, adminToken, map[string]any{
		"name":         "SendGrid Direct",
		"enabled":      true,
		"trigger_kind": "manual",
		"actions": []map[string]any{{
			"name": "SG", "enabled": true, "channel_id": sgChID,
			"target_config": map[string]any{
				"to":       []string{"alice@example.com"},
				"cc":       []string{"cc@example.com"},
				"bcc":      []string{"bcc@example.com"},
				"reply_to": "reply@example.com",
			},
		}},
	})
	sgRuleID := sgOnlyRule.JSON["id"].(string)
	doJSON(t, apiSrv.URL+"/api/v1/rules/"+sgRuleID+"/run", http.MethodPost, adminToken, map[string]any{
		"source_path": sampleCSV,
	})
	_, _ = application.Worker.ProcessOnce(ctx)
	mu.Lock()
	sgNormalBytes, _ := json.Marshal(lastSendGridBody)
	mu.Unlock()
	expectedB64 := base64.StdEncoding.EncodeToString([]byte("id,amount\n1,42.50\n"))
	if !strings.Contains(string(sgNormalBytes), expectedB64) ||
		!strings.Contains(string(sgNormalBytes), `"cc@example.com"`) ||
		!strings.Contains(string(sgNormalBytes), `"bcc@example.com"`) ||
		!strings.Contains(string(sgNormalBytes), `"reply@example.com"`) {
		t.Fatalf("SendGrid payload missing attachment/cc/bcc/reply_to: %s", string(sgNormalBytes))
	}

	// 5. Stage 1 failure cascades ERR_STAGE_DEPENDENCY_FAILED to Stage 2 staged deliveries.
	s3FailNext.Store(true)
	failRun := doJSON(t, apiSrv.URL+"/api/v1/rules/"+twoStageRuleID+"/run", http.MethodPost, adminToken, map[string]any{
		"source_path": sampleCSV,
	})
	failDlvs := failRun.JSON["deliveries"].([]any)
	var stagedID string
	for _, item := range failDlvs {
		m := item.(map[string]any)
		if m["status"] == "staged" {
			stagedID = m["id"].(string)
			break
		}
	}
	_, _ = application.Worker.ProcessOnce(ctx) // S3 fails permanently (403)
	s3FailNext.Store(false)
	stagedAfter, err := application.Store.GetDelivery(ctx, stagedID)
	if err != nil || stagedAfter.Status != domain.DeliveryFailed || stagedAfter.LastErrorCode != domain.ErrCodeStageDependencyFailed {
		t.Fatalf("expected staged delivery to fail with ERR_STAGE_DEPENDENCY_FAILED, got status=%s code=%s err=%v",
			stagedAfter.Status, stagedAfter.LastErrorCode, err)
	}

	// 6. Built-in /d/{token} Signed Downloads (Range, headers, max_downloads cap, expiry) + Operator Snapshot Download.
	noS3Rule := doJSON(t, apiSrv.URL+"/api/v1/rules", http.MethodPost, adminToken, map[string]any{
		"name":         "Feishu Builtin Link",
		"enabled":      true,
		"trigger_kind": "manual",
		"actions": []map[string]any{{
			"name": "Feishu", "enabled": true, "channel_id": feishuChID,
		}},
	})
	noS3RuleID := noS3Rule.JSON["id"].(string)
	noS3Run := doJSON(t, apiSrv.URL+"/api/v1/rules/"+noS3RuleID+"/run", http.MethodPost, adminToken, map[string]any{
		"source_path": sampleCSV,
	})
	noS3Dlv := noS3Run.JSON["deliveries"].([]any)[0].(map[string]any)
	noS3DlvID := noS3Dlv["id"].(string)
	noS3Atts := noS3Dlv["attachments"].([]any)
	dlURL := noS3Atts[0].(map[string]any)["download_url"].(string)
	if !strings.Contains(dlURL, "/d/wpd_") {
		t.Fatalf("expected built-in /d/wpd_ signed download URL, got %q", dlURL)
	}
	tokenPart := dlURL[strings.Index(dlURL, "/d/"):]

	// HEAD /d/{token}
	headResp, err := http.Head(apiSrv.URL + tokenPart)
	if err != nil || headResp.StatusCode != http.StatusOK {
		t.Fatalf("HEAD /d/{token} failed: resp=%v err=%v", headResp, err)
	}
	_ = headResp.Body.Close()

	// GET /d/{token} with HTTP Range
	rangeReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiSrv.URL+tokenPart, nil)
	rangeReq.Header.Set("Range", "bytes=0-4")
	rangeResp, err := http.DefaultClient.Do(rangeReq)
	if err != nil {
		t.Fatal(err)
	}
	rangeBody, _ := io.ReadAll(rangeResp.Body)
	_ = rangeResp.Body.Close()
	if rangeResp.StatusCode != http.StatusPartialContent || string(rangeBody) != "id,am" {
		t.Fatalf("expected 206 'id,am', got %d %q", rangeResp.StatusCode, string(rangeBody))
	}
	if rangeResp.Header.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(rangeResp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("missing security headers on /d/{token}: %v", rangeResp.Header)
	}

	// Test max_downloads cap -> 410 Gone on second GET.
	cappedTok, _ := security.GenerateOpaqueToken("wpd_")
	blobSHA := noS3Atts[0].(map[string]any)["blob_sha256"].(string)
	_, err = application.Store.CreateSignedDownload(ctx, domain.SignedDownload{
		TokenHash:    security.HashToken(cappedTok),
		BlobSHA256:   blobSHA,
		Filename:     "once.csv",
		ContentType:  "text/csv",
		Size:         17,
		MaxDownloads: 1,
		ExpiresAt:    now.Add(1 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	firstHit, _ := http.Get(apiSrv.URL + "/d/" + cappedTok)
	_ = firstHit.Body.Close()
	if firstHit.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on first capped download, got %d", firstHit.StatusCode)
	}
	secondHit, _ := http.Get(apiSrv.URL + "/d/" + cappedTok)
	_ = secondHit.Body.Close()
	if secondHit.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone after max_downloads=1 reached, got %d", secondHit.StatusCode)
	}

	// Operator retained snapshot download: GET /api/v1/deliveries/{id}/attachments/0/download.
	opReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiSrv.URL+"/api/v1/deliveries/"+noS3DlvID+"/attachments/0/download", nil)
	opReq.Header.Set("Authorization", "Bearer "+adminToken)
	opResp, err := http.DefaultClient.Do(opReq)
	if err != nil {
		t.Fatal(err)
	}
	opBody, _ := io.ReadAll(opResp.Body)
	_ = opResp.Body.Close()
	if opResp.StatusCode != http.StatusOK || string(opBody) != "id,amount\n1,42.50\n" {
		t.Fatalf("operator snapshot download failed: %d %q", opResp.StatusCode, string(opBody))
	}

	// 7. Scoped API Key + Streaming Ingest (200 vs 403 + Idempotency-Key).
	keyRes := doJSON(t, apiSrv.URL+"/api/v1/api-keys", http.MethodPost, adminToken, map[string]any{
		"name":             "CI Push Key",
		"role":             "operator",
		"allowed_rule_ids": []string{noS3RuleID},
	})
	if keyRes.StatusCode != http.StatusOK {
		t.Fatalf("create api key failed: %d %s", keyRes.StatusCode, keyRes.Body)
	}
	scopedToken := keyRes.JSON["token"].(string)
	if !strings.HasPrefix(scopedToken, "wpk_") {
		t.Fatalf("expected wpk_ token, got %q", scopedToken)
	}

	// Allowed rule multipart ingest -> 200 OK.
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "build.tar.gz")
	_, _ = fw.Write([]byte("fake-tarball-bytes"))
	_ = mw.WriteField("variables", `{"env":"staging"}`)
	_ = mw.Close()

	ingReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, apiSrv.URL+"/api/v1/rules/"+noS3RuleID+"/ingest", &mpBuf)
	ingReq.Header.Set("Authorization", "Bearer "+scopedToken)
	ingReq.Header.Set("Content-Type", mw.FormDataContentType())
	ingReq.Header.Set("Idempotency-Key", "ci-run-42")
	ingResp, err := http.DefaultClient.Do(ingReq)
	if err != nil {
		t.Fatal(err)
	}
	ingBody, _ := io.ReadAll(ingResp.Body)
	_ = ingResp.Body.Close()
	if ingResp.StatusCode != http.StatusOK {
		t.Fatalf("scoped ingest failed: %d %s", ingResp.StatusCode, string(ingBody))
	}
	if strings.Contains(string(ingBody), "snapshot_path") || strings.Contains(string(ingBody), dataDir) {
		t.Fatalf("/ingest response leaked internal snapshot_path: %s", string(ingBody))
	}
	var ingJSON map[string]any
	_ = json.Unmarshal(ingBody, &ingJSON)
	if int(ingJSON["deliveries_created"].(float64)) != 1 {
		t.Fatalf("expected 1 delivery created on ingest, got %s", string(ingBody))
	}
	if replay, _ := ingJSON["idempotent_replay"].(bool); replay {
		t.Fatalf("expected fresh ingest idempotent_replay=false, got %s", string(ingBody))
	}
	freshDlvs := ingJSON["deliveries"].([]any)
	if len(freshDlvs) != 1 {
		t.Fatalf("expected 1 delivery in fresh ingest response, got %s", string(ingBody))
	}
	origIngestDlvID := freshDlvs[0].(map[string]any)["id"].(string)

	// Duplicate Idempotency-Key -> deliveries_created == 0, idempotent_replay == true, and original deliveries returned (without snapshot_path).
	ingDupReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, apiSrv.URL+"/api/v1/rules/"+noS3RuleID+"/ingest", strings.NewReader("same"))
	ingDupReq.Header.Set("Authorization", "Bearer "+scopedToken)
	ingDupReq.Header.Set("Content-Type", "application/octet-stream")
	ingDupReq.Header.Set("X-Filename", "build.tar.gz")
	ingDupReq.Header.Set("Idempotency-Key", "ci-run-42")
	ingDupResp, _ := http.DefaultClient.Do(ingDupReq)
	ingDupBody, _ := io.ReadAll(ingDupResp.Body)
	_ = ingDupResp.Body.Close()
	if strings.Contains(string(ingDupBody), "snapshot_path") || strings.Contains(string(ingDupBody), dataDir) {
		t.Fatalf("/ingest replay leaked internal snapshot_path: %s", string(ingDupBody))
	}
	var ingDupJSON map[string]any
	_ = json.Unmarshal(ingDupBody, &ingDupJSON)
	if int(ingDupJSON["deliveries_created"].(float64)) != 0 {
		t.Fatalf("expected idempotent replay to create 0 new deliveries, got %s", string(ingDupBody))
	}
	if replay, _ := ingDupJSON["idempotent_replay"].(bool); !replay {
		t.Fatalf("expected idempotent_replay=true on replay, got %s", string(ingDupBody))
	}
	replayedDlvs, _ := ingDupJSON["deliveries"].([]any)
	if len(replayedDlvs) != 1 || replayedDlvs[0].(map[string]any)["id"] != origIngestDlvID {
		t.Fatalf("expected idempotent replay to return original delivery %q, got %s", origIngestDlvID, string(ingDupBody))
	}

	// Verify /run idempotent replay and /deliveries API responses never expose snapshot_path.
	runIdem1 := doJSON(t, apiSrv.URL+"/api/v1/rules/"+noS3RuleID+"/run", http.MethodPost, adminToken, map[string]any{
		"source_path":     sampleCSV,
		"idempotency_key": "manual-idem-99",
	})
	if runIdem1.StatusCode != http.StatusOK || strings.Contains(runIdem1.Body, "snapshot_path") || strings.Contains(runIdem1.Body, dataDir) {
		t.Fatalf("/run failed or leaked snapshot_path: %d %s", runIdem1.StatusCode, runIdem1.Body)
	}
	origRunDlvID := runIdem1.JSON["deliveries"].([]any)[0].(map[string]any)["id"].(string)
	runIdem2 := doJSON(t, apiSrv.URL+"/api/v1/rules/"+noS3RuleID+"/run", http.MethodPost, adminToken, map[string]any{
		"source_path":     sampleCSV,
		"idempotency_key": "manual-idem-99",
	})
	if runIdem2.StatusCode != http.StatusOK ||
		int(runIdem2.JSON["deliveries_created"].(float64)) != 0 ||
		runIdem2.JSON["idempotent_replay"] != true ||
		len(runIdem2.JSON["deliveries"].([]any)) != 1 ||
		runIdem2.JSON["deliveries"].([]any)[0].(map[string]any)["id"] != origRunDlvID {
		t.Fatalf("/run idempotent replay unexpected response: %d %s", runIdem2.StatusCode, runIdem2.Body)
	}
	getDlvRes := doJSON(t, apiSrv.URL+"/api/v1/deliveries/"+origIngestDlvID, http.MethodGet, adminToken, nil)
	if getDlvRes.StatusCode != http.StatusOK || strings.Contains(getDlvRes.Body, "snapshot_path") || strings.Contains(getDlvRes.Body, dataDir) {
		t.Fatalf("GET /deliveries/{id} failed or leaked snapshot_path: %d %s", getDlvRes.StatusCode, getDlvRes.Body)
	}
	listDlvRes := doJSON(t, apiSrv.URL+"/api/v1/deliveries?rule_id="+noS3RuleID, http.MethodGet, adminToken, nil)
	if listDlvRes.StatusCode != http.StatusOK || strings.Contains(listDlvRes.Body, "snapshot_path") || strings.Contains(listDlvRes.Body, dataDir) {
		t.Fatalf("GET /deliveries failed or leaked snapshot_path: %d %s", listDlvRes.StatusCode, listDlvRes.Body)
	}

	// Disallowed rule ingest -> 403 Forbidden.
	forbIngReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, apiSrv.URL+"/api/v1/rules/"+sgRuleID+"/ingest", strings.NewReader("nope"))
	forbIngReq.Header.Set("Authorization", "Bearer "+scopedToken)
	forbIngReq.Header.Set("Content-Type", "application/octet-stream")
	forbIngResp, _ := http.DefaultClient.Do(forbIngReq)
	_ = forbIngResp.Body.Close()
	if forbIngResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for out-of-scope rule ingest, got %d", forbIngResp.StatusCode)
	}

	// Scoped API key cannot list channels -> 403 Forbidden.
	forbCh := doJSON(t, apiSrv.URL+"/api/v1/channels", http.MethodGet, scopedToken, nil)
	if forbCh.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for scoped API key accessing /channels, got %d", forbCh.StatusCode)
	}

	// 8. Per-run dry_run on POST /api/v1/rules/{id}/run (0 outbound webhook calls).
	whOnlyRule := doJSON(t, apiSrv.URL+"/api/v1/rules", http.MethodPost, adminToken, map[string]any{
		"name":         "Webhook DryRun Rule",
		"enabled":      true,
		"trigger_kind": "manual",
		"actions":      []map[string]any{{"name": "Hook", "enabled": true, "channel_id": whChID}},
	})
	whRuleID := whOnlyRule.JSON["id"].(string)
	hitsBeforeDry := webhookHits.Load()
	dryRunRes := doJSON(t, apiSrv.URL+"/api/v1/rules/"+whRuleID+"/run", http.MethodPost, adminToken, map[string]any{
		"dry_run": true,
	})
	if dryRunRes.StatusCode != http.StatusOK {
		t.Fatalf("per-run dry_run failed: %d %s", dryRunRes.StatusCode, dryRunRes.Body)
	}
	_, _ = application.Worker.ProcessOnce(ctx)
	if webhookHits.Load() != hitsBeforeDry {
		t.Fatalf("expected 0 outbound webhook calls during per-run dry_run")
	}

	// 9. >35 MiB S3 Multipart Upload Streaming (3 parts: 16 MiB + 16 MiB + 3 MiB).
	bigFile := filepath.Join(watchDir, "big-35mb.bin")
	f, err := os.Create(bigFile)
	if err != nil {
		t.Fatal(err)
	}
	chunk := bytes.Repeat([]byte("A"), 1<<20) // 1 MiB
	for range 35 {
		if _, err := f.Write(chunk); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
	}
	_ = f.Close()

	s3OnlyRule := doJSON(t, apiSrv.URL+"/api/v1/rules", http.MethodPost, adminToken, map[string]any{
		"name":         "Large S3 Multipart",
		"enabled":      true,
		"trigger_kind": "manual",
		"actions": []map[string]any{{
			"name": "Upload Big", "enabled": true, "channel_id": s3ChID,
			"target_config": map[string]any{"key_template": "large/{{ file.name }}"},
		}},
	})
	s3RuleID := s3OnlyRule.JSON["id"].(string)
	bigRun := doJSON(t, apiSrv.URL+"/api/v1/rules/"+s3RuleID+"/run", http.MethodPost, adminToken, map[string]any{
		"source_path": bigFile,
	})
	if bigRun.StatusCode != http.StatusOK {
		t.Fatalf("big S3 run failed: %d %s", bigRun.StatusCode, bigRun.Body)
	}
	// Drain any pending deliveries including the big S3 upload.
	for range 3 {
		n, _ := application.Worker.ProcessOnce(ctx)
		if n == 0 {
			break
		}
	}

	mu.Lock()
	mpInit, mpParts, mpComp, mpBytes := s3MultipartInit, s3MultipartParts, s3MultipartComplete, s3MultipartTotalBytes
	mu.Unlock()
	if mpInit != 1 || mpParts != 3 || mpComp != 1 || mpBytes != 35<<20 {
		t.Fatalf("expected 35 MiB S3 multipart upload (init=1 parts=3 complete=1 bytes=%d), got init=%d parts=%d complete=%d bytes=%d",
			35<<20, mpInit, mpParts, mpComp, mpBytes)
	}

	// 10. Ops APIs: Storage Stats, Storage GC, Audit Logs, Server-side q Search.
	statsRes := doJSON(t, apiSrv.URL+"/api/v1/storage/stats", http.MethodGet, adminToken, nil)
	if statsRes.StatusCode != http.StatusOK || int(statsRes.JSON["blob_count"].(float64)) < 2 {
		t.Fatalf("storage stats failed: %d %s", statsRes.StatusCode, statsRes.Body)
	}
	gcRes := doJSON(t, apiSrv.URL+"/api/v1/storage/gc", http.MethodPost, adminToken, nil)
	if gcRes.StatusCode != http.StatusOK {
		t.Fatalf("storage gc failed: %d %s", gcRes.StatusCode, gcRes.Body)
	}
	auditRes := doJSON(t, apiSrv.URL+"/api/v1/audit-logs?limit=20", http.MethodGet, adminToken, nil)
	if auditRes.StatusCode != http.StatusOK || int(auditRes.JSON["total"].(float64)) < 5 {
		t.Fatalf("audit logs failed: %d %s", auditRes.StatusCode, auditRes.Body)
	}
	searchRes := doJSON(t, apiSrv.URL+"/api/v1/deliveries?q=SendGrid", http.MethodGet, adminToken, nil)
	if searchRes.StatusCode != http.StatusOK || int(searchRes.JSON["total"].(float64)) < 1 {
		t.Fatalf("deliveries server-side search failed: %d %s", searchRes.StatusCode, searchRes.Body)
	}

	// 11. Short-lived operator download ticket + Range-safe /d/{token} + /ingest guards + composer/preview path redaction.
	ticketRes := doJSON(t, apiSrv.URL+"/api/v1/deliveries/"+noS3DlvID+"/attachments/0/ticket", http.MethodPost, adminToken, nil)
	if ticketRes.StatusCode != http.StatusOK {
		t.Fatalf("issue download ticket failed: %d %s", ticketRes.StatusCode, ticketRes.Body)
	}
	ticketURL := ticketRes.JSON["download_url"].(string)
	tResp, err := http.Get(apiSrv.URL + ticketURL)
	if err != nil {
		t.Fatal(err)
	}
	tBody, _ := io.ReadAll(tResp.Body)
	_ = tResp.Body.Close()
	if tResp.StatusCode != http.StatusOK || string(tBody) != "id,amount\n1,42.50\n" {
		t.Fatalf("ticket download failed: %d %q", tResp.StatusCode, string(tBody))
	}
	badTicketResp, _ := http.Get(apiSrv.URL + "/api/v1/deliveries/" + noS3DlvID + "/attachments/0/download?ticket=tampered.sig")
	_ = badTicketResp.Body.Close()
	if badTicketResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for tampered download ticket, got %d", badTicketResp.StatusCode)
	}

	// Range-safe /d/{token} max_downloads=1: bytes=0-4 + bytes=5-9 both succeed, then fresh GET returns 410 Gone.
	rangeCapTok, _ := security.GenerateOpaqueToken("wpd_")
	_, err = application.Store.CreateSignedDownload(ctx, domain.SignedDownload{
		TokenHash:    security.HashToken(rangeCapTok),
		BlobSHA256:   blobSHA,
		Filename:     "range.csv",
		ContentType:  "text/csv",
		Size:         17,
		MaxDownloads: 1,
		ExpiresAt:    now.Add(1 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	r1, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiSrv.URL+"/d/"+rangeCapTok, nil)
	r1.Header.Set("Range", "bytes=0-4")
	resp1, _ := http.DefaultClient.Do(r1)
	_ = resp1.Body.Close()
	if resp1.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 for bytes=0-4, got %d", resp1.StatusCode)
	}
	r2, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiSrv.URL+"/d/"+rangeCapTok, nil)
	r2.Header.Set("Range", "bytes=5-9")
	deny, e := http.DefaultClient.Do(r2)
	if e != nil {
		t.Fatal(e)
	}
	_ = deny.Body.Close()
	if deny.StatusCode != http.StatusGone {
		t.Fatal("capped share needs the transfer lease for continuation")
	}
	for _, cookie := range resp1.Cookies() {
		r2.AddCookie(cookie)
	}
	resp2, _ := http.DefaultClient.Do(r2)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 for continuation range bytes=5-9 without burning max_downloads=1, got %d", resp2.StatusCode)
	}
	resp3, _ := http.Get(apiSrv.URL + "/d/" + rangeCapTok)
	_ = resp3.Body.Close()
	if resp3.StatusCode != http.StatusGone {
		t.Fatalf("expected 410 Gone on second full download after max_downloads=1, got %d", resp3.StatusCode)
	}

	// /ingest rejects JSON Content-Type (400) and disabled rules (409).
	jsonIngReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, apiSrv.URL+"/api/v1/rules/"+noS3RuleID+"/ingest", strings.NewReader(`{"a":1}`))
	jsonIngReq.Header.Set("Authorization", "Bearer "+adminToken)
	jsonIngReq.Header.Set("Content-Type", "application/json")
	jsonIngResp, _ := http.DefaultClient.Do(jsonIngReq)
	_ = jsonIngResp.Body.Close()
	if jsonIngResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for application/json on /ingest, got %d", jsonIngResp.StatusCode)
	}

	disabledRule := doJSON(t, apiSrv.URL+"/api/v1/rules", http.MethodPost, adminToken, map[string]any{
		"name":         "Disabled Ingest Rule",
		"enabled":      false,
		"trigger_kind": "manual",
		"actions":      []map[string]any{{"name": "Feishu", "enabled": true, "channel_id": feishuChID}},
	})
	disRuleID := disabledRule.JSON["id"].(string)
	disIngReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, apiSrv.URL+"/api/v1/rules/"+disRuleID+"/ingest", strings.NewReader("data"))
	disIngReq.Header.Set("Authorization", "Bearer "+adminToken)
	disIngReq.Header.Set("Content-Type", "application/octet-stream")
	disIngReq.Header.Set("X-Filename", "a.bin")
	disIngResp, _ := http.DefaultClient.Do(disIngReq)
	_ = disIngResp.Body.Close()
	if disIngResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for disabled rule on /ingest, got %d", disIngResp.StatusCode)
	}

	// composer/preview webhook envelope strips host absolute paths.
	whPrev := doJSON(t, apiSrv.URL+"/api/v1/composer/preview", http.MethodPost, adminToken, map[string]any{
		"driver": "webhook",
	})
	if whPrev.StatusCode != http.StatusOK {
		t.Fatalf("composer/preview webhook failed: %d %s", whPrev.StatusCode, whPrev.Body)
	}
	if strings.Contains(whPrev.Body, "/watch/reports/") {
		t.Fatalf("composer/preview webhook leaked host path: %s", whPrev.Body)
	}

	// composer/preview IM structured card renders all 6 summary_fields and localizes labels for zh-CN.
	for _, imDrv := range []string{"feishu", "slack", "dingtalk", "discord", "telegram"} {
		imPrev := doJSON(t, apiSrv.URL+"/api/v1/composer/preview", http.MethodPost, adminToken, map[string]any{
			"driver":         imDrv,
			"format_mode":    "structured",
			"summary_fields": []string{"file.name", "file.size", "rule.name", "event.type", "attachments", "download_url"},
			"locale":         "zh-CN",
		})
		if imPrev.StatusCode != http.StatusOK {
			t.Fatalf("composer/preview %s failed: %d %s", imDrv, imPrev.StatusCode, imPrev.Body)
		}
		for _, want := range []string{"文件", "大小", "规则", "事件", "附件", "下载链接", "https://watchpost.local/d/wpd_preview"} {
			if !strings.Contains(imPrev.Body, want) {
				t.Fatalf("composer/preview %s zh-CN missing %q: %s", imDrv, want, imPrev.Body)
			}
		}
	}
}

func TestProductionSetupTokenRequiredOnLoopback(t *testing.T) {
	ctx := context.Background()
	clk := gatewayClock{t: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)}
	dataDir := t.TempDir()
	watchDir := t.TempDir()

	cfg := config.Default()
	cfg.Environment = "production"
	cfg.DataDir = dataDir
	cfg.WatchRoots = []string{watchDir}

	application, err := app.Build(ctx, app.BuildOptions{Config: cfg, Clock: clk})
	if err != nil {
		t.Fatalf("app.Build production: %v", err)
	}
	defer func() { _ = application.Store.Close() }()

	apiSrv := httptest.NewServer(application.API.Handler())
	defer apiSrv.Close()

	// Unauthenticated pre-setup /api/v1/meta must not expose watch_roots, sandbox_unrestricted, or environment.
	metaRes := doJSON(t, apiSrv.URL+"/api/v1/meta", http.MethodGet, "", nil)
	if metaRes.StatusCode != http.StatusOK {
		t.Fatalf("pre-setup /meta failed: %d %s", metaRes.StatusCode, metaRes.Body)
	}
	for _, hiddenKey := range []string{"watch_roots", "sandbox_unrestricted", "environment"} {
		if _, exists := metaRes.JSON[hiddenKey]; exists {
			t.Fatalf("pre-setup production /meta leaked %q: %s", hiddenKey, metaRes.Body)
		}
	}

	// Loopback requests in production mode (e.g. from a same-host reverse proxy) must still require setup_token.
	statusRes := doJSON(t, apiSrv.URL+"/api/v1/auth/status", http.MethodGet, "", nil)
	if statusRes.StatusCode != http.StatusOK || statusRes.JSON["setup_token_required"] != true {
		t.Fatalf("expected setup_token_required=true on loopback in production, got %d %s", statusRes.StatusCode, statusRes.Body)
	}

	noTokSetup := doJSON(t, apiSrv.URL+"/api/v1/auth/setup", http.MethodPost, "", map[string]any{
		"username": "admin",
		"email":    "admin@example.com",
		"password": "SuperSecurePassword123!",
	})
	if noTokSetup.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when setup_token is omitted on loopback in production, got %d %s", noTokSetup.StatusCode, noTokSetup.Body)
	}

	rawTok, err := os.ReadFile(filepath.Join(dataDir, ".setup.token"))
	if err != nil {
		t.Fatalf("expected .setup.token file in production data dir: %v", err)
	}
	okSetup := doJSON(t, apiSrv.URL+"/api/v1/auth/setup", http.MethodPost, "", map[string]any{
		"username":    "admin",
		"email":       "admin@example.com",
		"password":    "SuperSecurePassword123!",
		"setup_token": strings.TrimSpace(string(rawTok)),
	})
	if okSetup.StatusCode != http.StatusOK || okSetup.JSON["token"] == "" {
		t.Fatalf("expected setup with .setup.token to succeed on loopback in production, got %d %s", okSetup.StatusCode, okSetup.Body)
	}
}
