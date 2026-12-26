package app_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/app"
	"github.com/T4HD3R/watchpost/internal/config"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

func TestEndToEndFanOutEmailAndHMACWebhook(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	watchDir := t.TempDir()
	outsideDir := t.TempDir()
	clk := domain.NewFakeClock(time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC))

	// Mock HTTP Mail gateway and HMAC-verified Webhook receiver.
	var mu sync.Mutex
	var mailPayload map[string]any
	var webhookBody []byte
	var webhookSig, webhookTS, webhookDeliveryID string

	mailSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		_ = json.Unmarshal(raw, &mailPayload)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_e2e_001"}`))
	}))
	defer mailSrv.Close()

	webhookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		webhookBody = raw
		webhookSig = r.Header.Get("X-Watchpost-Signature")
		webhookTS = r.Header.Get("X-Watchpost-Timestamp")
		webhookDeliveryID = r.Header.Get("X-Watchpost-Delivery")
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer webhookSrv.Close()

	cfg := config.Default()
	cfg.DataDir = dataDir
	cfg.WatchRoots = []string{watchDir}
	cfg.WebhookAllowPrivate = true // allow loopback httptest servers in this E2E test

	application, err := app.Build(ctx, app.BuildOptions{Config: cfg, Clock: clk})
	if err != nil {
		t.Fatalf("app.Build failed: %v", err)
	}
	defer func() { _ = application.Store.Close() }()

	apiSrv := httptest.NewServer(application.API.Handler())
	defer apiSrv.Close()

	// 1. Verify OpenAPI 3.1 schema is served automatically by Huma v2.
	oaResp, err := http.Get(apiSrv.URL + "/openapi.json")
	if err != nil || oaResp.StatusCode != http.StatusOK {
		t.Fatalf("expected /openapi.json 200, err=%v", err)
	}
	_ = oaResp.Body.Close()

	// 2. Complete initial setup -> auth becomes active automatically.
	setupRes := doJSON(t, apiSrv.URL+"/api/v1/auth/setup", http.MethodPost, "", map[string]any{
		"username": "admin",
		"email":    "admin@example.com",
		"password": "super-strong-password",
	})
	if setupRes.StatusCode != http.StatusOK {
		t.Fatalf("setup failed: %d %s", setupRes.StatusCode, setupRes.Body)
	}
	token := setupRes.JSON["token"].(string)

	// Unauthenticated access to protected route must now return 401.
	unauth := doJSON(t, apiSrv.URL+"/api/v1/channels", http.MethodGet, "", nil)
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 after setup, got %d", unauth.StatusCode)
	}

	// 3. Sandbox rejects watch source outside configured watch roots.
	badSrc := doJSON(t, apiSrv.URL+"/api/v1/watch-sources", http.MethodPost, token, map[string]any{
		"name":    "Escape Attempt",
		"path":    outsideDir,
		"enabled": true,
	})
	if badSrc.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for outside watch source, got %d %s", badSrc.StatusCode, badSrc.Body)
	}

	// Valid watch source inside sandbox succeeds.
	goodSrc := doJSON(t, apiSrv.URL+"/api/v1/watch-sources", http.MethodPost, token, map[string]any{
		"name":           "Daily Drop",
		"path":           watchDir,
		"include_globs":  []string{"*.csv"},
		"settle_seconds": 1,
		"enabled":        true,
	})
	if goodSrc.StatusCode != http.StatusOK {
		t.Fatalf("create watch source failed: %d %s", goodSrc.StatusCode, goodSrc.Body)
	}
	srcID := goodSrc.JSON["id"].(string)

	// 4. Create unified Email (http_mail) and Webhook (HMAC) channels.
	mailCh := doJSON(t, apiSrv.URL+"/api/v1/channels", http.MethodPost, token, map[string]any{
		"name":    "Mock Mail Gateway",
		"driver":  "http_mail",
		"enabled": true,
		"config":  map[string]any{"endpoint": mailSrv.URL, "api_key": "mail-secret-key"},
	})
	if mailCh.StatusCode != http.StatusOK {
		t.Fatalf("create mail channel failed: %d %s", mailCh.StatusCode, mailCh.Body)
	}
	mailCfg := mailCh.JSON["config"].(map[string]any)
	if mailCfg["api_key"] != security.RedactedMask {
		t.Fatalf("expected redacted api_key in response, got %v", mailCfg["api_key"])
	}
	mailChID := mailCh.JSON["id"].(string)

	hmacSecret := "whsec_e2e_signing_secret"
	hookCh := doJSON(t, apiSrv.URL+"/api/v1/channels", http.MethodPost, token, map[string]any{
		"name":    "Downstream Pipeline",
		"driver":  "webhook",
		"enabled": true,
		"config": map[string]any{
			"url":         webhookSrv.URL,
			"auth_type":   "hmac",
			"hmac_secret": hmacSecret,
		},
	})
	if hookCh.StatusCode != http.StatusOK {
		t.Fatalf("create webhook channel failed: %d %s", hookCh.StatusCode, hookCh.Body)
	}
	hookChID := hookCh.JSON["id"].(string)

	// Pick seeded builtin file-delivery template.
	tplList := doJSON(t, apiSrv.URL+"/api/v1/templates?category=email", http.MethodGet, token, nil)
	tplItems := tplList.JSON["items"].([]any)
	tplID := tplItems[0].(map[string]any)["id"].(string)

	// 5. Create ONE rule that fans out to TWO actions (Email + Webhook).
	ruleRes := doJSON(t, apiSrv.URL+"/api/v1/rules", http.MethodPost, token, map[string]any{
		"name":            "Revenue Dispatch",
		"enabled":         true,
		"trigger_kind":    "file_change",
		"watch_source_id": srcID,
		"timezone":        "UTC",
		"actions": []map[string]any{
			{
				"name":        "Notify Finance Email",
				"enabled":     true,
				"channel_id":  mailChID,
				"template_id": tplID,
				"target_config": map[string]any{
					"to": []string{"finance@example.com"},
				},
				"attachment_rules": []map[string]any{
					{
						"pattern":        "{file}",
						"rename_pattern": `^raw_(\d{8})\.csv$`,
						"rename_replace": "Finance-Report-{1}.csv",
						"required":       true,
					},
				},
			},
			{
				"name":       "Trigger ETL Webhook",
				"enabled":    true,
				"channel_id": hookChID,
				"target_config": map[string]any{
					"payload_mode": "envelope",
				},
			},
		},
	})
	if ruleRes.StatusCode != http.StatusOK {
		t.Fatalf("create rule failed: %d %s", ruleRes.StatusCode, ruleRes.Body)
	}
	ruleID := ruleRes.JSON["id"].(string)

	// 6. Drop a file in watchDir aligned with the frozen clock and trigger reconcile scan via API.
	dropped := filepath.Join(watchDir, "raw_20261123.csv")
	if err := os.WriteFile(dropped, []byte("region,amount\nUS,1200\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dropped, clk.Now(), clk.Now()); err != nil {
		t.Fatal(err)
	}
	scanRes := doJSON(t, apiSrv.URL+"/api/v1/watch-sources/"+srcID+"/scan", http.MethodPost, token, map[string]any{
		"lookback_seconds": 300,
	})
	if scanRes.StatusCode != http.StatusOK {
		t.Fatalf("reconcile scan failed: %d %s", scanRes.StatusCode, scanRes.Body)
	}

	// Process queued deliveries synchronously via WorkerPool.ProcessOnce.
	processed, err := application.Worker.ProcessOnce(ctx)
	if err != nil {
		t.Fatalf("ProcessOnce failed: %v", err)
	}
	if processed != 2 {
		t.Fatalf("expected 2 fanned-out deliveries processed, got %d", processed)
	}

	// 7. Assert Email received renamed attachment + rendered Block HTML.
	mu.Lock()
	defer mu.Unlock()
	if mailPayload == nil {
		t.Fatal("mock mail server did not receive request")
	}
	if !strings.Contains(mailPayload["html"].(string), "Finance-Report-20261123.csv") {
		t.Fatalf("expected rendered block HTML to list renamed attachment")
	}
	atts := mailPayload["attachments"].([]any)
	if len(atts) != 1 || atts[0].(map[string]any)["filename"] != "Finance-Report-20261123.csv" {
		t.Fatalf("expected renamed attachment filename, got %v", atts)
	}

	// 8. Assert Webhook received valid HMAC-SHA256 signature and envelope schema.
	if len(webhookBody) == 0 || webhookDeliveryID == "" {
		t.Fatal("mock webhook server did not receive request")
	}
	mac := hmac.New(sha256.New, []byte(hmacSecret))
	_, _ = mac.Write([]byte(webhookTS + "."))
	_, _ = mac.Write(webhookBody)
	expectedSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if webhookSig != expectedSig {
		t.Fatalf("HMAC signature mismatch: got %s want %s", webhookSig, expectedSig)
	}

	// 9. Assert delivery list shows 2 succeeded deliveries for the rule.
	dlvList := doJSON(t, apiSrv.URL+"/api/v1/deliveries?rule_id="+ruleID+"&status=succeeded", http.MethodGet, token, nil)
	if dlvList.StatusCode != http.StatusOK {
		t.Fatalf("list deliveries failed: %d", dlvList.StatusCode)
	}
	if int(dlvList.JSON["total"].(float64)) != 2 {
		t.Fatalf("expected 2 succeeded deliveries, got %v", dlvList.JSON["total"])
	}
}

type jsonResp struct {
	StatusCode int
	Body       string
	JSON       map[string]any
}

func doJSON(t *testing.T, targetURL, method, token string, payload any) jsonResp {
	t.Helper()
	return doJSONContext(t, t.Context(), targetURL, method, token, payload)
}
func doJSONContext(t *testing.T, ctx context.Context, targetURL, method, token string, payload any) jsonResp {
	t.Helper()
	var bodyReader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	return jsonResp{
		StatusCode: resp.StatusCode,
		Body:       string(raw),
		JSON:       parsed,
	}
}
