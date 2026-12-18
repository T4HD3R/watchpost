package app_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/app"
	"github.com/T4HD3R/watchpost/internal/config"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

func TestFullEcosystemAndFeatureParity(t *testing.T) {
	ctx := context.Background()
	clk := domain.NewFakeClock(time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC))
	watchDir := t.TempDir()

	var slackHits, discordHits, tgHits, dtHits, fsHits, s3PutHits, alertHits atomic.Int32
	mockSink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/slack"):
			slackHits.Add(1)
			_, _ = w.Write([]byte("ok"))
		case strings.HasPrefix(r.URL.Path, "/discord"):
			discordHits.Add(1)
			_, _ = w.Write([]byte(`{"id":"disc_1"}`))
		case strings.HasPrefix(r.URL.Path, "/tg"):
			tgHits.Add(1)
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":99}}`))
		case strings.HasPrefix(r.URL.Path, "/dingtalk"):
			dtHits.Add(1)
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		case strings.HasPrefix(r.URL.Path, "/feishu"):
			fsHits.Add(1)
			_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
		case strings.HasPrefix(r.URL.Path, "/s3/"):
			if r.Method == http.MethodPut {
				s3PutHits.Add(1)
				w.Header().Set("ETag", `"etag-s2"`)
			}
			w.WriteHeader(http.StatusOK)
		case strings.HasPrefix(r.URL.Path, "/alert"):
			alertHits.Add(1)
			_, _ = w.Write([]byte("ok"))
		case strings.HasPrefix(r.URL.Path, "/fail-permanent"):
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"bad payload"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockSink.Close()

	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.WatchRoots = []string{watchDir}
	cfg.WebhookAllowPrivate = true

	application, err := app.Build(ctx, app.BuildOptions{Config: cfg, Clock: clk})
	if err != nil {
		t.Fatalf("app.Build failed: %v", err)
	}
	defer func() { _ = application.Store.Close() }()

	apiSrv := httptest.NewServer(application.API.Handler())
	defer apiSrv.Close()

	// 1. Setup admin & verify all 12 channel drivers are exposed in /api/v1/meta.
	setupRes := doJSON(t, apiSrv.URL+"/api/v1/auth/setup", http.MethodPost, "", map[string]any{
		"username": "admin",
		"email":    "admin@example.com",
		"password": "super-strong-password",
	})
	if setupRes.StatusCode != http.StatusOK {
		t.Fatalf("setup failed: %d %s", setupRes.StatusCode, setupRes.Body)
	}
	token := setupRes.JSON["token"].(string)

	metaRes := doJSON(t, apiSrv.URL+"/api/v1/meta", http.MethodGet, "", nil)
	drivers := metaRes.JSON["drivers"].([]any)
	if len(drivers) != 12 {
		t.Fatalf("expected 12 registered drivers, got %d: %v", len(drivers), drivers)
	}

	// 2. Create watch source + all 6 Session-2 channels (Slack, Discord, Telegram, DingTalk, Feishu, S3) + Alert Slack.
	wsRes := doJSON(t, apiSrv.URL+"/api/v1/watch-sources", http.MethodPost, token, map[string]any{
		"name": "Exports", "path": watchDir, "enabled": true,
	})
	wsID := wsRes.JSON["id"].(string)

	createCh := func(name, driver string, cfg map[string]any) string {
		t.Helper()
		res := doJSON(t, apiSrv.URL+"/api/v1/channels", http.MethodPost, token, map[string]any{
			"name": name, "driver": driver, "enabled": true, "config": cfg,
		})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("create channel %s (%s) failed: %d %s", name, driver, res.StatusCode, res.Body)
		}
		return res.JSON["id"].(string)
	}

	slackID := createCh("Slack Primary", "slack", map[string]any{"webhook_url": mockSink.URL + "/slack"})
	discordID := createCh("Discord Ops", "discord", map[string]any{"webhook_url": mockSink.URL + "/discord"})
	tgID := createCh("Telegram Bot", "telegram", map[string]any{"bot_token": "tok123", "default_chat_id": "-1001", "api_base_url": mockSink.URL + "/tg"})
	dtID := createCh("DingTalk Bot", "dingtalk", map[string]any{"webhook_url": mockSink.URL + "/dingtalk", "secret": "SEC_dt"})
	fsID := createCh("Feishu Bot", "feishu", map[string]any{"webhook_url": mockSink.URL + "/feishu", "secret": "fs_sec"})
	s3ID := createCh("MinIO Archive", "s3", map[string]any{
		"endpoint": mockSink.URL + "/s3", "bucket": "archive", "region": "us-east-1",
		"access_key_id": "AK_TEST", "secret_access_key": "SK_TEST", "force_path_style": true,
	})
	alertID := createCh("Bypass Alert Slack", "slack", map[string]any{"webhook_url": mockSink.URL + "/alert"})
	failingHookID := createCh("Broken Webhook", "webhook", map[string]any{"url": mockSink.URL + "/fail-permanent"})

	// 3. Configure bypass status notifications (on failure & auto-pause).
	ntfRes := doJSON(t, apiSrv.URL+"/api/v1/settings/notifications", http.MethodPut, token, map[string]any{
		"enabled":               true,
		"channel_ids":           []string{alertID},
		"on_delivery_failed":    true,
		"on_rule_auto_paused":   true,
		"dedupe_window_seconds": 300,
	})
	if ntfRes.StatusCode != http.StatusOK {
		t.Fatalf("save notification settings failed: %d %s", ntfRes.StatusCode, ntfRes.Body)
	}

	// 4. Create one rule fanning out to all 6 new channel drivers + 1 rule that triggers permanent failure & auto-pause.
	fanOutRule := doJSON(t, apiSrv.URL+"/api/v1/rules", http.MethodPost, token, map[string]any{
		"name":            "Multi-Channel Broadcast",
		"enabled":         true,
		"trigger_kind":    "file_change",
		"watch_source_id": wsID,
		"timezone":        "UTC",
		"actions": []map[string]any{
			{"name": "Slack", "enabled": true, "channel_id": slackID, "target_config": map[string]any{"summary_fields": []string{"file_name", "file_size"}}},
			{"name": "Discord", "enabled": true, "channel_id": discordID},
			{"name": "Telegram", "enabled": true, "channel_id": tgID},
			{"name": "DingTalk", "enabled": true, "channel_id": dtID},
			{"name": "Feishu", "enabled": true, "channel_id": fsID},
			{"name": "S3", "enabled": true, "channel_id": s3ID, "target_config": map[string]any{"key_template": "{YYYY}/{MM}/{{ file.name }}"}},
		},
	})
	if fanOutRule.StatusCode != http.StatusOK {
		t.Fatalf("create fan-out rule failed: %d %s", fanOutRule.StatusCode, fanOutRule.Body)
	}
	fanOutRuleID := fanOutRule.JSON["id"].(string)

	// Drop a file and trigger manual run.
	dropFile := filepath.Join(watchDir, "report.csv")
	if err := os.WriteFile(dropFile, []byte("a,b\n1,2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runRes := doJSON(t, apiSrv.URL+"/api/v1/rules/"+fanOutRuleID+"/run", http.MethodPost, token, map[string]any{
		"source_path": dropFile,
	})
	if runRes.StatusCode != http.StatusOK {
		t.Fatalf("manual run failed: %d %s", runRes.StatusCode, runRes.Body)
	}

	// Two-Stage Store -> Notify: Stage 1 processes S3 (n1=1), releasing Stage 2 IM deliveries (n2=5).
	n1, err := application.Worker.ProcessOnce(ctx)
	if err != nil || n1 != 1 {
		t.Fatalf("expected 1 Stage 1 delivery processed, got n1=%d err=%v", n1, err)
	}
	n2, err := application.Worker.ProcessOnce(ctx)
	if err != nil || n2 != 5 {
		t.Fatalf("expected 5 Stage 2 deliveries processed, got n2=%d err=%v", n2, err)
	}
	if slackHits.Load() != 1 || discordHits.Load() != 1 || tgHits.Load() != 1 ||
		dtHits.Load() != 1 || fsHits.Load() != 1 || s3PutHits.Load() != 1 {
		t.Fatalf("not all 6 drivers dispatched: slack=%d discord=%d tg=%d dt=%d fs=%d s3=%d",
			slackHits.Load(), discordHits.Load(), tgHits.Load(), dtHits.Load(), fsHits.Load(), s3PutHits.Load())
	}

	// Trigger permanent failure with auto_pause_threshold=1 -> fires delivery.failed + rule.auto_paused bypass notifications.
	failRule := doJSON(t, apiSrv.URL+"/api/v1/rules", http.MethodPost, token, map[string]any{
		"name":                 "Broken Pipeline",
		"enabled":              true,
		"trigger_kind":         "manual",
		"auto_pause_enabled":   true,
		"auto_pause_threshold": 1,
		"actions":              []map[string]any{{"name": "Fail", "enabled": true, "channel_id": failingHookID}},
	})
	failRuleID := failRule.JSON["id"].(string)
	doJSON(t, apiSrv.URL+"/api/v1/rules/"+failRuleID+"/run", http.MethodPost, token, map[string]any{})
	_, _ = application.Worker.ProcessOnce(ctx)
	if alertHits.Load() != 2 {
		t.Fatalf("expected 2 bypass alerts (delivery.failed + rule.auto_paused), got %d", alertHits.Load())
	}

	// 5. Unauthenticated /metrics must return 401; authenticated /metrics exposes Watchpost gauges incl. staged.
	unauthMetrics, err := http.Get(apiSrv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthMetrics.Body.Close()
	if unauthMetrics.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /metrics, got %d", unauthMetrics.StatusCode)
	}
	mReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiSrv.URL+"/metrics", nil)
	mReq.Header.Set("Authorization", "Bearer "+token)
	mResp, err := http.DefaultClient.Do(mReq)
	if err != nil {
		t.Fatal(err)
	}
	mBody, _ := io.ReadAll(mResp.Body)
	_ = mResp.Body.Close()
	mText := string(mBody)
	for _, want := range []string{
		"watchpost_deliveries_enqueued_total",
		"watchpost_deliveries_completed_total",
		"watchpost_delivery_duration_seconds",
		"watchpost_rule_auto_pauses_total",
		"watchpost_status_notifications_total",
		`watchpost_queue_depth{state="staged"}`,
	} {
		if !strings.Contains(mText, want) {
			t.Fatalf("expected metric %q in /metrics output", want)
		}
	}

	// Verify unauthenticated /api/v1/meta omits watch_roots, sandbox_unrestricted, and environment.
	unauthMeta := doJSON(t, apiSrv.URL+"/api/v1/meta", http.MethodGet, "", nil)
	if unauthMeta.StatusCode != http.StatusOK {
		t.Fatalf("expected unauthenticated /api/v1/meta 200, got %d %s", unauthMeta.StatusCode, unauthMeta.Body)
	}
	for _, hiddenKey := range []string{"watch_roots", "sandbox_unrestricted", "environment"} {
		if _, exists := unauthMeta.JSON[hiddenKey]; exists {
			t.Fatalf("expected unauthenticated /api/v1/meta to omit %q, got %s", hiddenKey, unauthMeta.Body)
		}
	}

	// Verify ingest-only API key (even with 0 allowed_rule_ids) gets 403 on /api/v1/meta and /metrics.
	rawIngestKey, err := security.GenerateOpaqueToken("wpk_")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.Store.CreateAPIKey(ctx, domain.APIKey{
		Name:       "Ingest Only CI",
		KeyPrefix:  rawIngestKey[:12],
		TokenHash:  security.HashToken(rawIngestKey),
		Role:       domain.RoleOperator,
		IngestOnly: true,
		CreatedBy:  "admin",
	}); err != nil {
		t.Fatal(err)
	}
	scopedMeta := doJSON(t, apiSrv.URL+"/api/v1/meta", http.MethodGet, rawIngestKey, nil)
	if scopedMeta.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for ingest-only API key on /api/v1/meta, got %d %s", scopedMeta.StatusCode, scopedMeta.Body)
	}
	scopedMetricsReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiSrv.URL+"/metrics", nil)
	scopedMetricsReq.Header.Set("Authorization", "Bearer "+rawIngestKey)
	scopedMetricsResp, err := http.DefaultClient.Do(scopedMetricsReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = scopedMetricsResp.Body.Close()
	if scopedMetricsResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for ingest-only API key on /metrics, got %d", scopedMetricsResp.StatusCode)
	}

	// 6. Test Template Revisions & Rollback + Duplicate + Security Guards.
	tplCreate := doJSON(t, apiSrv.URL+"/api/v1/templates", http.MethodPost, token, map[string]any{
		"id": "new", "is_builtin": true, "version": 99,
		"key": "custom-ops", "name": "Custom Ops v1", "category": "im", "mode": "markdown", "markdown_tpl": "Version One", "enabled": true,
	})
	if tplCreate.StatusCode != http.StatusOK {
		t.Fatalf("create template failed: %d %s", tplCreate.StatusCode, tplCreate.Body)
	}
	tplID := tplCreate.JSON["id"].(string)
	isBuiltin, _ := tplCreate.JSON["is_builtin"].(bool)
	if tplID == "new" || isBuiltin || int(tplCreate.JSON["version"].(float64)) != 1 {
		t.Fatalf("expected server-owned template fields to ignore caller forgery: %s", tplCreate.Body)
	}

	tplGet := doJSON(t, apiSrv.URL+"/api/v1/templates/"+tplID, http.MethodGet, token, nil)
	if tplGet.StatusCode != http.StatusOK || tplGet.JSON["key"] != "custom-ops" {
		t.Fatalf("get template failed: %d %s", tplGet.StatusCode, tplGet.Body)
	}

	tplUpd := doJSON(t, apiSrv.URL+"/api/v1/templates/"+tplID, http.MethodPut, token, map[string]any{
		"key": "custom-ops", "name": "Custom Ops v2", "category": "im", "mode": "markdown", "markdown_tpl": "Version Two", "enabled": true, "version": 1,
	})
	if tplUpd.StatusCode != http.StatusOK || int(tplUpd.JSON["version"].(float64)) != 2 {
		t.Fatalf("update template failed: %d %s", tplUpd.StatusCode, tplUpd.Body)
	}

	// Stale optimistic concurrency version must fail with 409 Conflict.
	tplConflict := doJSON(t, apiSrv.URL+"/api/v1/templates/"+tplID, http.MethodPut, token, map[string]any{
		"key": "custom-ops", "category": "im", "name": "Stale Overwrite", "mode": "markdown", "markdown_tpl": "Stale", "enabled": true, "version": 1,
	})
	if tplConflict.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on stale template update, got %d %s", tplConflict.StatusCode, tplConflict.Body)
	}

	revs := doJSON(t, apiSrv.URL+"/api/v1/templates/"+tplID+"/revisions", http.MethodGet, token, nil)
	if len(revs.JSON["items"].([]any)) != 2 {
		t.Fatalf("expected 2 template revisions, got %v", revs.JSON["items"])
	}

	rb := doJSON(t, apiSrv.URL+"/api/v1/templates/"+tplID+"/rollback", http.MethodPost, token, map[string]any{"version": 1})
	if rb.StatusCode != http.StatusOK || rb.JSON["markdown_tpl"] != "Version One" || int(rb.JSON["version"].(float64)) != 3 {
		t.Fatalf("rollback failed: %d %s", rb.StatusCode, rb.Body)
	}

	// 7. Test Entity Duplication endpoints (WatchSource, Channel, Template, Rule).
	if res := doJSON(t, apiSrv.URL+"/api/v1/watch-sources/"+wsID+"/duplicate", http.MethodPost, token, map[string]any{}); res.StatusCode != http.StatusOK || res.JSON["enabled"].(bool) {
		t.Fatalf("duplicate watch source failed: %d %s", res.StatusCode, res.Body)
	}
	if res := doJSON(t, apiSrv.URL+"/api/v1/channels/"+slackID+"/duplicate", http.MethodPost, token, map[string]any{}); res.StatusCode != http.StatusOK || res.JSON["config"].(map[string]any)["webhook_url"] != security.RedactedMask {
		t.Fatalf("duplicate channel failed: %d %s", res.StatusCode, res.Body)
	}
	if res := doJSON(t, apiSrv.URL+"/api/v1/templates/"+tplID+"/duplicate", http.MethodPost, token, map[string]any{}); res.StatusCode != http.StatusOK {
		t.Fatalf("duplicate template failed: %d %s", res.StatusCode, res.Body)
	}
	if res := doJSON(t, apiSrv.URL+"/api/v1/rules/"+fanOutRuleID+"/duplicate", http.MethodPost, token, map[string]any{}); res.StatusCode != http.StatusOK || len(res.JSON["actions"].([]any)) != 6 {
		t.Fatalf("duplicate rule failed: %d %s", res.StatusCode, res.Body)
	}

	// 8. Test Format Studio Preview (Slack + S3).
	prevSlack := doJSON(t, apiSrv.URL+"/api/v1/composer/preview", http.MethodPost, token, map[string]any{
		"driver":         "slack",
		"format_mode":    "structured",
		"summary_fields": []string{"file_name", "file_size"},
	})
	if prevSlack.StatusCode != http.StatusOK || prevSlack.JSON["payload"] == nil {
		t.Fatalf("composer preview slack failed: %d %s", prevSlack.StatusCode, prevSlack.Body)
	}
	prevS3 := doJSON(t, apiSrv.URL+"/api/v1/composer/preview", http.MethodPost, token, map[string]any{
		"driver":       "s3",
		"prefix":       "exports",
		"key_template": "{YYYY}/{MM}/{{ attachment.delivered_name }}",
	})
	if prevS3.StatusCode != http.StatusOK || prevS3.JSON["s3_keys"].([]any)[0] != "exports/2026/11/Sales-Report-20261123.csv" {
		t.Fatalf("composer preview s3 failed: %d %s", prevS3.StatusCode, prevS3.Body)
	}

	// 9. Export config bundle and import into a brand-new Watchpost instance!
	expRes := doJSON(t, apiSrv.URL+"/api/v1/settings/export", http.MethodGet, token, nil)
	if expRes.StatusCode != http.StatusOK {
		t.Fatalf("export failed: %d %s", expRes.StatusCode, expRes.Body)
	}

	cfg2 := config.Default()
	cfg2.DataDir = t.TempDir()
	cfg2.WatchRoots = []string{watchDir}
	cfg2.WebhookAllowPrivate = true
	app2, err := app.Build(ctx, app.BuildOptions{Config: cfg2, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app2.Store.Close() }()
	apiSrv2 := httptest.NewServer(app2.API.Handler())
	defer apiSrv2.Close()

	// Pre-setup auth is closed: unauthenticated import must be rejected with 401.
	unauthImp := doJSON(t, apiSrv2.URL+"/api/v1/settings/import", http.MethodPost, "", map[string]any{
		"dry_run": true,
		"bundle":  expRes.JSON,
	})
	if unauthImp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated pre-setup import, got %d %s", unauthImp.StatusCode, unauthImp.Body)
	}

	// Setup admin on app2 before importing.
	setupRes2 := doJSON(t, apiSrv2.URL+"/api/v1/auth/setup", http.MethodPost, "", map[string]any{
		"username": "admin2", "email": "admin2@example.com", "password": "strong-password-123",
	})
	if setupRes2.StatusCode != http.StatusOK {
		t.Fatalf("app2 setup failed: %d %s", setupRes2.StatusCode, setupRes2.Body)
	}
	token2 := setupRes2.JSON["token"].(string)

	// Dry-run import first.
	dryImp := doJSON(t, apiSrv2.URL+"/api/v1/settings/import", http.MethodPost, token2, map[string]any{
		"dry_run": true,
		"bundle":  expRes.JSON,
	})
	if dryImp.StatusCode != http.StatusOK || !dryImp.JSON["dry_run"].(bool) {
		t.Fatalf("dry-run import failed: %d %s", dryImp.StatusCode, dryImp.Body)
	}

	// Live import into app2.
	liveImp := doJSON(t, apiSrv2.URL+"/api/v1/settings/import", http.MethodPost, token2, map[string]any{
		"dry_run": false,
		"bundle":  expRes.JSON,
	})
	if liveImp.StatusCode != http.StatusOK {
		t.Fatalf("live import failed: %d %s", liveImp.StatusCode, liveImp.Body)
	}
	createdMap := liveImp.JSON["created"].(map[string]any)
	if int(createdMap["rules"].(float64)) < 2 || int(createdMap["channels"].(float64)) < 8 {
		t.Fatalf("unexpected import counts: %+v", createdMap)
	}

	// 10. OIDC Provider CRUD + public start + callback via HTTP API (RS256 JWKS + allowed origin).
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var expectedChallenge, expectedNonce, idpURL string
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 idpURL,
				"authorization_endpoint": idpURL + "/auth",
				"token_endpoint":         idpURL + "/token",
				"userinfo_endpoint":      idpURL + "/userinfo",
				"jwks_uri":               idpURL + "/jwks",
			})
		case "/jwks":
			eBytes := big.NewInt(int64(rsaKey.E)).Bytes()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA",
					"kid": "s2-key",
					"alg": "RS256",
					"n":   base64.RawURLEncoding.EncodeToString(rsaKey.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(eBytes),
				}},
			})
		case "/token":
			_ = r.ParseForm()
			sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != expectedChallenge {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			hdrBytes, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": "s2-key"})
			payBytes, _ := json.Marshal(map[string]any{
				"iss":                idpURL,
				"sub":                "sso_user_1",
				"aud":                "wp-client",
				"exp":                clk.Now().Add(10 * time.Minute).Unix(),
				"nonce":              expectedNonce,
				"preferred_username": "sso_operator",
				"email":              "op@example.com",
				"email_verified":     true,
				"name":               "SSO Operator",
			})
			sigInput := base64.RawURLEncoding.EncodeToString(hdrBytes) + "." + base64.RawURLEncoding.EncodeToString(payBytes)
			h := sha256.Sum256([]byte(sigInput))
			sig, _ := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, h[:])
			idToken := sigInput + "." + base64.RawURLEncoding.EncodeToString(sig)
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok_ok", "id_token": idToken, "token_type": "Bearer"})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub": "sso_user_1", "preferred_username": "sso_operator", "email": "op@example.com", "name": "SSO Operator",
			})
		}
	}))
	defer idp.Close()
	idpURL = idp.URL

	provRes := doJSON(t, apiSrv.URL+"/api/v1/settings/oidc-providers", http.MethodPost, token, map[string]any{
		"slug": "okta", "name": "Okta SSO", "issuer_url": idpURL,
		"client_id": "wp-client", "client_secret": "wp-secret",
		"default_role": "operator", "auto_create_users": true, "enabled": true,
	})
	if provRes.StatusCode != http.StatusOK || provRes.JSON["client_secret"] != security.RedactedMask {
		t.Fatalf("create OIDC provider failed: %d %s", provRes.StatusCode, provRes.Body)
	}

	pubList := doJSON(t, apiSrv.URL+"/api/v1/auth/oidc/providers", http.MethodGet, "", nil)
	if pubList.StatusCode != http.StatusOK || len(pubList.JSON["items"].([]any)) != 1 {
		t.Fatalf("public OIDC list failed: %d %s", pubList.StatusCode, pubList.Body)
	}

	redirectURI := "http://localhost:5173/callback"
	startRes := doJSON(t, apiSrv.URL+"/api/v1/auth/oidc/okta/start?redirect_uri="+url.QueryEscape(redirectURI), http.MethodGet, "", nil)
	if startRes.StatusCode != http.StatusOK {
		t.Fatalf("OIDC start failed: %d %s", startRes.StatusCode, startRes.Body)
	}
	authU, _ := url.Parse(startRes.JSON["authorization_url"].(string))
	expectedChallenge = authU.Query().Get("code_challenge")
	expectedNonce = authU.Query().Get("nonce")

	cbRes := doJSON(t, apiSrv.URL+"/api/v1/auth/oidc/okta/callback", http.MethodPost, "", map[string]any{
		"code": "code123", "state": startRes.JSON["state"], "redirect_uri": redirectURI,
	})
	if cbRes.StatusCode != http.StatusOK || cbRes.JSON["user"].(map[string]any)["role"] != string(domain.RoleOperator) {
		t.Fatalf("OIDC callback failed: %d %s", cbRes.StatusCode, cbRes.Body)
	}

	// 11. Verify full audit log coverage for auth login/failure, user CRUD, template lifecycle, and settings export.
	badLogin := doJSON(t, apiSrv.URL+"/api/v1/auth/login", http.MethodPost, "", map[string]any{
		"username": "admin",
		"password": "wrong-secret-password-never-log",
	})
	if badLogin.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d %s", badLogin.StatusCode, badLogin.Body)
	}
	okLogin := doJSON(t, apiSrv.URL+"/api/v1/auth/login", http.MethodPost, "", map[string]any{
		"username": "admin",
		"password": "super-strong-password",
	})
	if okLogin.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on valid login, got %d %s", okLogin.StatusCode, okLogin.Body)
	}

	uCreate := doJSON(t, apiSrv.URL+"/api/v1/users", http.MethodPost, token, map[string]any{
		"username":     "audit_operator",
		"email":        "audit.op@example.com",
		"display_name": "Audit Operator",
		"password":     "OperatorPass123!",
		"role":         "operator",
	})
	if uCreate.StatusCode != http.StatusOK {
		t.Fatalf("create user failed: %d %s", uCreate.StatusCode, uCreate.Body)
	}
	uID := uCreate.JSON["id"].(string)
	uUpdate := doJSON(t, apiSrv.URL+"/api/v1/users/"+uID, http.MethodPut, token, map[string]any{
		"email":        "audit.op@example.com",
		"display_name": "Audit Operator Updated",
		"role":         "viewer",
		"enabled":      true,
	})
	if uUpdate.StatusCode != http.StatusOK {
		t.Fatalf("update user failed: %d %s", uUpdate.StatusCode, uUpdate.Body)
	}
	uDel := doJSON(t, apiSrv.URL+"/api/v1/users/"+uID, http.MethodDelete, token, nil)
	if uDel.StatusCode != http.StatusOK {
		t.Fatalf("delete user failed: %d %s", uDel.StatusCode, uDel.Body)
	}

	tplDel := doJSON(t, apiSrv.URL+"/api/v1/templates/"+tplID, http.MethodDelete, token, nil)
	if tplDel.StatusCode != http.StatusOK {
		t.Fatalf("delete template failed: %d %s", tplDel.StatusCode, tplDel.Body)
	}

	auditLogsRes := doJSON(t, apiSrv.URL+"/api/v1/audit-logs?limit=200", http.MethodGet, token, nil)
	if auditLogsRes.StatusCode != http.StatusOK {
		t.Fatalf("list audit logs failed: %d %s", auditLogsRes.StatusCode, auditLogsRes.Body)
	}
	if strings.Contains(auditLogsRes.Body, "wrong-secret-password-never-log") ||
		strings.Contains(auditLogsRes.Body, "super-strong-password") ||
		strings.Contains(auditLogsRes.Body, "OperatorPass123!") {
		t.Fatalf("audit logs leaked plaintext password: %s", auditLogsRes.Body)
	}
	seenActions := map[string]bool{}
	for _, rawItem := range auditLogsRes.JSON["items"].([]any) {
		item := rawItem.(map[string]any)
		if act, ok := item["action"].(string); ok {
			seenActions[act] = true
		}
	}
	for _, wantAction := range []string{
		"auth.login",
		"auth.login_failed",
		"user.create",
		"user.update",
		"user.delete",
		"template.create",
		"template.update",
		"template.rollback",
		"template.delete",
		"settings.export",
	} {
		if !seenActions[wantAction] {
			t.Fatalf("expected audit action %q to be recorded; seen=%v", wantAction, seenActions)
		}
	}
}
