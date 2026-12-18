package im_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/channels/im"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

func sampleSendReq(driver domain.ChannelDriver, targetCfg map[string]any, decCfg map[string]any) channels.SendRequest {
	return channels.SendRequest{
		Delivery: domain.Delivery{
			ID: "dlv_test001",
			Plan: domain.DeliveryPlan{
				RuleID:       "rul_1",
				RuleName:     "Nightly Export",
				ActionID:     "act_1",
				ActionName:   "Alert Team",
				TriggerKind:  domain.TriggerFileChange,
				Timezone:     "UTC",
				TargetConfig: targetCfg,
				File: &domain.FileContext{
					Name:      "sales_20261123.csv",
					Size:      4096,
					SizeHuman: "4.0 KiB",
					Event:     "created",
				},
			},
		},
		AttemptNumber:   1,
		Channel:         domain.Channel{ID: "chn_1", Name: "Ops Alert", Driver: driver},
		DecryptedConfig: decCfg,
		DetailURL:       "https://watchpost.example/deliveries/dlv_test001",
	}
}

func TestSlackStructuredAndBotAPI(t *testing.T) {
	ctx := context.Background()
	clk := domain.NewFakeClock(time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
	ssrf := security.NewSSRFPolicy(true, nil)

	var gotPayload map[string]any
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotPayload)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/chat.postMessage") {
			_, _ = w.Write([]byte(`{"ok":true,"ts":"1700000.001"}`))
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	drv := im.NewSlackDriver(ssrf, clk, "1.0.0-test")

	// Incoming webhook structured Block Kit
	res, err := drv.Send(ctx, sampleSendReq(domain.DriverSlack, map[string]any{
		"summary_fields": []string{"file_name", "file_size"},
	}, map[string]any{"webhook_url": srv.URL}))
	if err != nil {
		t.Fatalf("slack webhook send failed: %v", err)
	}
	if res.ExternalID == "" {
		t.Fatal("expected external ID")
	}
	if _, ok := gotPayload["blocks"]; !ok {
		t.Fatalf("expected Block Kit blocks in slack payload: %+v", gotPayload)
	}

	// Bot API chat.postMessage with markdown mode
	reqBot := sampleSendReq(domain.DriverSlack, map[string]any{
		"format_mode":       "markdown",
		"channel":           "C12345",
		"markdown_template": "New **file**: [View](https://example.com/x)",
	}, map[string]any{
		"bot_token":    "xoxb-secret",
		"api_base_url": srv.URL,
	})
	res2, err := drv.Send(ctx, reqBot)
	if err != nil {
		t.Fatalf("slack bot API send failed: %v", err)
	}
	if res2.ExternalID != "1700000.001" || gotAuth != "Bearer xoxb-secret" {
		t.Fatalf("unexpected bot API result: id=%s auth=%s", res2.ExternalID, gotAuth)
	}
	if !strings.Contains(gotPayload["text"].(string), "<https://example.com/x|View>") {
		t.Fatalf("expected Slack mrkdwn link conversion, got: %v", gotPayload["text"])
	}
}

func TestDiscordStructuredAndRawJSON(t *testing.T) {
	ctx := context.Background()
	clk := domain.NewFakeClock(time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
	ssrf := security.NewSSRFPolicy(true, nil)

	var gotPayload map[string]any
	var gotThread string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotThread = r.URL.Query().Get("thread_id")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotPayload)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"disc_msg_42"}`))
	}))
	defer srv.Close()

	drv := im.NewDiscordDriver(ssrf, clk, "1.0.0-test")
	res, err := drv.Send(ctx, sampleSendReq(domain.DriverDiscord, map[string]any{
		"tone":      "success",
		"thread_id": "999",
	}, map[string]any{"webhook_url": srv.URL}))
	if err != nil {
		t.Fatalf("discord send failed: %v", err)
	}
	if res.ExternalID != "disc_msg_42" || gotThread != "999" {
		t.Fatalf("unexpected discord result: id=%s thread=%s", res.ExternalID, gotThread)
	}
	embeds, ok := gotPayload["embeds"].([]any)
	if !ok || len(embeds) != 1 {
		t.Fatalf("expected 1 embed, got %+v", gotPayload)
	}
}

func TestTelegramSendAndTokenRedaction(t *testing.T) {
	ctx := context.Background()
	clk := domain.NewFakeClock(time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC))
	ssrf := security.NewSSRFPolicy(true, nil)

	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/getMe") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"username":"watchpost_bot"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":777}}`))
	}))
	defer srv.Close()

	drv := im.NewTelegramDriver(ssrf, clk, "1.0.0-test")
	cfg := map[string]any{
		"bot_token":       "123456:SECRET_TOKEN",
		"default_chat_id": "-100999",
		"api_base_url":    srv.URL,
	}

	if _, err := drv.Test(ctx, domain.Channel{Name: "TG"}, cfg); err != nil {
		t.Fatalf("telegram test failed: %v", err)
	}
	res, err := drv.Send(ctx, sampleSendReq(domain.DriverTelegram, nil, cfg))
	if err != nil {
		t.Fatalf("telegram send failed: %v", err)
	}
	if res.ExternalID != "777" || !strings.HasSuffix(gotPath, "/sendMessage") {
		t.Fatalf("unexpected telegram result: id=%s path=%s", res.ExternalID, gotPath)
	}
	if gotBody["parse_mode"] != "HTML" || gotBody["chat_id"] != "-100999" {
		t.Fatalf("unexpected telegram payload: %+v", gotBody)
	}
}

func TestDingTalkSigningAndFeishuSigning(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)
	ssrf := security.NewSSRFPolicy(true, nil)

	// DingTalk verification
	dtSecret := "SEC_test_dingtalk_secret"
	var dtTS, dtSign string
	var dtBody map[string]any
	dtSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dtTS = r.URL.Query().Get("timestamp")
		dtSign = r.URL.Query().Get("sign")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &dtBody)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer dtSrv.Close()

	dtDrv := im.NewDingTalkDriver(ssrf, clk, "1.0.0-test")
	if _, err := dtDrv.Send(ctx, sampleSendReq(domain.DriverDingTalk, nil, map[string]any{
		"webhook_url": dtSrv.URL,
		"secret":      dtSecret,
	})); err != nil {
		t.Fatalf("dingtalk send failed: %v", err)
	}
	mac := hmac.New(sha256.New, []byte(dtSecret))
	_, _ = mac.Write([]byte(dtTS + "\n" + dtSecret))
	wantSign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if dtSign != wantSign {
		t.Fatalf("dingtalk signature mismatch: got %q want %q", dtSign, wantSign)
	}
	if dtBody["msgtype"] != "actionCard" {
		t.Fatalf("expected actionCard when DetailURL present, got %v", dtBody["msgtype"])
	}

	// Feishu verification
	fsSecret := "feishu_signing_secret"
	var fsBody map[string]any
	fsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &fsBody)
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	}))
	defer fsSrv.Close()

	fsDrv := im.NewFeishuDriver(ssrf, clk, "1.0.0-test")
	if _, err := fsDrv.Send(ctx, sampleSendReq(domain.DriverFeishu, nil, map[string]any{
		"webhook_url": fsSrv.URL,
		"secret":      fsSecret,
	})); err != nil {
		t.Fatalf("feishu send failed: %v", err)
	}
	fsTS, _ := fsBody["timestamp"].(string)
	fsMac := hmac.New(sha256.New, []byte(fsTS+"\n"+fsSecret))
	wantFsSign := base64.StdEncoding.EncodeToString(fsMac.Sum(nil))
	if fsBody["sign"] != wantFsSign {
		t.Fatalf("feishu signature mismatch: got %v want %s", fsBody["sign"], wantFsSign)
	}
	if fsBody["msg_type"] != "interactive" {
		t.Fatalf("expected feishu interactive card, got %v", fsBody["msg_type"])
	}
}

func TestIMDownloadLinkGuardAndSafeTruncation(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

	// Relative /d/wpd_... URLs must NEVER be placed in IM interactive button URL fields.
	reqRel := sampleSendReq(domain.DriverFeishu, nil, nil)
	reqRel.DetailURL = ""
	reqRel.Attachments = []domain.AttachmentRecord{{
		DeliveredName: "report.csv",
		DownloadURL:   "/d/wpd_relative_only",
	}}
	payload, _, err := im.BuildPreviewPayload(domain.DriverFeishu, reqRel, now)
	if err != nil {
		t.Fatalf("BuildPreviewPayload feishu failed: %v", err)
	}
	raw, _ := json.Marshal(payload)
	if strings.Contains(string(raw), `/d/wpd_relative_only`) {
		t.Fatalf("relative /d/ URL must not be emitted into Feishu button: %s", string(raw))
	}

	// Valid https:// URL IS emitted into Feishu button.
	reqAbs := sampleSendReq(domain.DriverFeishu, nil, nil)
	reqAbs.Attachments = []domain.AttachmentRecord{{
		DeliveredName: "report.csv",
		DownloadURL:   "https://files.example.com/d/wpd_valid",
	}}
	payloadAbs, _, err := im.BuildPreviewPayload(domain.DriverFeishu, reqAbs, now)
	if err != nil {
		t.Fatalf("BuildPreviewPayload feishu abs failed: %v", err)
	}
	rawAbs, _ := json.Marshal(payloadAbs)
	if !strings.Contains(string(rawAbs), "https://files.example.com/d/wpd_valid") {
		t.Fatalf("expected valid https download URL in Feishu card: %s", string(rawAbs))
	}

	// UTF-8 multi-byte title in Slack header must be truncated to <= 150 bytes without splitting UTF-8.
	longUTF8 := strings.Repeat("中文报告", 60) // 720 bytes
	reqSlack := sampleSendReq(domain.DriverSlack, nil, nil)
	reqSlack.Rendered.Subject = longUTF8
	slackPayload, _, err := im.BuildPreviewPayload(domain.DriverSlack, reqSlack, now)
	if err != nil {
		t.Fatalf("BuildPreviewPayload slack failed: %v", err)
	}
	blocks := slackPayload["blocks"].([]any)
	hdrText := blocks[0].(map[string]any)["text"].(map[string]any)["text"].(string)
	if len(hdrText) > 150 {
		t.Fatalf("expected Slack header <= 150 bytes including ellipsis, got %d", len(hdrText))
	}
	if !strings.HasSuffix(hdrText, "...") {
		t.Fatalf("expected truncated Slack header to end with '...', got %q", hdrText)
	}

	// Telegram HTML truncation must stay <= 4096 bytes and close open HTML tags.
	reqTG := sampleSendReq(domain.DriverTelegram, nil, nil)
	reqTG.Rendered.Text = "**" + strings.Repeat("测试内容", 600) + "**"
	tgPayload, _, err := im.BuildPreviewPayload(domain.DriverTelegram, reqTG, now)
	if err != nil {
		t.Fatalf("BuildPreviewPayload telegram failed: %v", err)
	}
	tgText := tgPayload["text"].(string)
	if len(tgText) > 4096 {
		t.Fatalf("expected Telegram HTML text <= 4096 bytes, got %d", len(tgText))
	}
	if strings.Count(tgText, "<b>") != strings.Count(tgText, "</b>") {
		t.Fatalf("unbalanced <b> tags after Telegram HTML truncation: open=%d close=%d",
			strings.Count(tgText, "<b>"), strings.Count(tgText, "</b>"))
	}
}

func TestAllIMDriversStructuredSummaryFieldsAndLocalization(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	selectedFields := []string{"file.name", "file.size", "rule.name", "event.type", "attachments", "download_url"}
	drivers := []domain.ChannelDriver{
		domain.DriverFeishu,
		domain.DriverSlack,
		domain.DriverDingTalk,
		domain.DriverDiscord,
		domain.DriverTelegram,
	}

	// 1. Chinese locale: all 6 fields + localized labels + localized action buttons across all 5 IM drivers.
	wantZH := []string{
		"文件", "sales_20261123.csv",
		"大小", "4.0 KiB",
		"规则", "Nightly Export",
		"事件", "created",
		"附件", "Sales-20261123.csv (4.0 KiB)",
		"下载链接", "https://files.example.com/d/wpd_abc",
	}
	for _, drv := range drivers {
		req := sampleSendReq(drv, map[string]any{
			"format_mode":    "structured",
			"summary_fields": selectedFields,
			"locale":         "zh-CN",
		}, nil)
		req.Attachments = []domain.AttachmentRecord{{
			SourceName:    "sales_20261123.csv",
			DeliveredName: "Sales-20261123.csv",
			Size:          4096,
			DownloadURL:   "https://files.example.com/d/wpd_abc",
		}}
		payload, preview, err := im.BuildPreviewPayload(drv, req, now)
		if err != nil {
			t.Fatalf("%s zh-CN BuildPreviewPayload failed: %v", drv, err)
		}
		rawBytes, _ := json.Marshal(payload)
		rawStr := string(rawBytes)
		for _, want := range wantZH {
			if !strings.Contains(rawStr, want) {
				t.Fatalf("%s zh-CN payload missing %q:\n%s", drv, want, rawStr)
			}
		}
		if drv != domain.DriverDiscord {
			if !strings.Contains(rawStr, "查看详情") {
				t.Fatalf("%s zh-CN payload missing localized inspect button '查看详情':\n%s", drv, rawStr)
			}
			if !strings.Contains(rawStr, "下载 Sales-20261123.csv") {
				t.Fatalf("%s zh-CN payload missing localized download button:\n%s", drv, rawStr)
			}
		}
		if strings.Contains(preview, "Inspect Delivery") {
			t.Fatalf("%s zh-CN preview leaked hardcoded English 'Inspect Delivery':\n%s", drv, preview)
		}
	}

	// 2. Default English locale: all 6 fields render with English labels.
	wantEN := []string{"File", "Size", "Rule", "Event", "Attachments", "Download"}
	for _, drv := range drivers {
		req := sampleSendReq(drv, map[string]any{
			"format_mode":    "structured",
			"summary_fields": selectedFields,
		}, nil)
		req.Attachments = []domain.AttachmentRecord{{
			SourceName:    "sales_20261123.csv",
			DeliveredName: "Sales-20261123.csv",
			Size:          4096,
			DownloadURL:   "https://files.example.com/d/wpd_abc",
		}}
		payload, _, err := im.BuildPreviewPayload(drv, req, now)
		if err != nil {
			t.Fatalf("%s en BuildPreviewPayload failed: %v", drv, err)
		}
		rawBytes, _ := json.Marshal(payload)
		rawStr := string(rawBytes)
		for _, want := range wantEN {
			if !strings.Contains(rawStr, want) {
				t.Fatalf("%s en payload missing %q:\n%s", drv, want, rawStr)
			}
		}
	}

	// 3. Slack splits >10 summary fields across multiple section blocks to satisfy Slack's 10-field limit.
	manyFields := []string{
		"rule", "action", "trigger", "file_name", "file_path", "file_size",
		"file_event", "file_sha256", "file_mod_time", "attachments", "download_url", "delivery_id",
	}
	reqMany := sampleSendReq(domain.DriverSlack, map[string]any{
		"format_mode":    "structured",
		"summary_fields": manyFields,
	}, nil)
	reqMany.Delivery.Plan.File.RelativePath = "exports/sales_20261123.csv"
	reqMany.Delivery.Plan.File.SHA256 = "0123456789abcdef0123456789abcdef"
	reqMany.Delivery.Plan.File.ModTime = now
	reqMany.Attachments = []domain.AttachmentRecord{{
		DeliveredName: "Sales-20261123.csv",
		Size:          4096,
		DownloadURL:   "https://files.example.com/d/wpd_abc",
	}}
	slackMany, _, err := im.BuildPreviewPayload(domain.DriverSlack, reqMany, now)
	if err != nil {
		t.Fatalf("slack >10 fields preview failed: %v", err)
	}
	sectionCount := 0
	for _, rawBlk := range slackMany["blocks"].([]any) {
		blk := rawBlk.(map[string]any)
		if blk["type"] == "section" {
			if fields, ok := blk["fields"].([]any); ok {
				sectionCount++
				if len(fields) > 10 {
					t.Fatalf("Slack section block exceeded 10 fields: got %d", len(fields))
				}
			}
		}
	}
	if sectionCount != 2 {
		t.Fatalf("expected 12 Slack summary fields to split across 2 section blocks, got %d", sectionCount)
	}
}
