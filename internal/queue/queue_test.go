package queue

import (
	"context"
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

	"github.com/T4HD3R/watchpost/internal/blob"
	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/channels/email"
	"github.com/T4HD3R/watchpost/internal/channels/im"
	"github.com/T4HD3R/watchpost/internal/channels/webhook"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/metrics"
	"github.com/T4HD3R/watchpost/internal/notify"
	"github.com/T4HD3R/watchpost/internal/scheduler"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
	"github.com/T4HD3R/watchpost/internal/watcher"
)

func setupQueueTestHarness(t *testing.T, now time.Time) (
	*store.Store,
	*blob.Store,
	*channels.Registry,
	*watcher.AttachmentResolver,
	*security.PathSandbox,
	string,
	*domain.FakeClock,
) {
	t.Helper()
	ctx := context.Background()
	clk := domain.NewFakeClock(now)

	base := t.TempDir()
	watchDir := filepath.Join(base, "watch")
	blobsDir := filepath.Join(base, "blobs")
	snapsDir := filepath.Join(base, "snaps")
	if err := os.MkdirAll(watchDir, 0o750); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(ctx, store.Options{
		Path:  filepath.Join(base, "queue.sqlite3"),
		Clock: clk,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	bs, err := blob.NewStore(blobsDir, snapsDir, st, 50<<20, clk)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := security.NewPathSandbox([]string{watchDir}, blobsDir)
	if err != nil {
		t.Fatal(err)
	}

	key := []byte("0123456789abcdef0123456789abcdef")
	cipher, err := security.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	ssrf := security.NewSSRFPolicy(true, nil)
	reg := channels.NewRegistry(st, cipher, clk)
	email.RegisterAll(reg, ssrf, "test")
	im.RegisterAll(reg, ssrf, clk, "test")
	wh := webhook.NewDriver(ssrf, 10<<20, clk, "test")
	wh.SetSandbox(sb)
	reg.Register(wh)

	att := watcher.NewAttachmentResolver(sb, snapsDir, 25<<20, clk)
	return st, bs, reg, att, sb, watchDir, clk
}

func TestScheduledRulePermanentAttachmentFailureRecordsFailedAndStopsLoop(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	st, bs, reg, att, sb, watchDir, clk := setupQueueTestHarness(t, now)

	ws, err := st.CreateWatchSource(ctx, domain.WatchSource{
		Name:      "Scheduled Exports",
		Path:      watchDir,
		Recursive: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "Ops Email",
		Category: domain.CategoryEmail,
		Driver:   domain.DriverSMTP,
		Config:   map[string]any{"host": "127.0.0.1", "port": 2525},
		Enabled:  true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Prepare one stale file for the expired-attachment rule while keeping missing_* pattern unmatched.
	stalePath := filepath.Join(watchDir, "stale_report.csv")
	if err := os.WriteFile(stalePath, []byte("old-rows"), 0o600); err != nil {
		t.Fatal(err)
	}
	staleTime := now.Add(-45 * time.Minute)
	_ = os.Chtimes(stalePath, staleTime, staleTime)

	dueSlot := now.Add(-1 * time.Minute)
	missingRule, err := st.CreateRule(ctx, domain.Rule{
		Name:           "Hourly Missing Export",
		Enabled:        true,
		TriggerKind:    domain.TriggerSchedule,
		WatchSourceID:  &ws.ID,
		CronExpression: "0 * * * *",
		Timezone:       "UTC",
		NextRunAt:      &dueSlot,
		Actions: []domain.RuleAction{{
			Name:      "Email Missing",
			Enabled:   true,
			ChannelID: ch.ID,
			TargetConfig: map[string]any{
				"to": []string{"ops@example.com"},
			},
			AttachmentRules: []domain.AttachmentRule{{
				Pattern:       "missing_*.csv",
				Required:      true,
				MaxAgeMinutes: 15,
			}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	expiredRule, err := st.CreateRule(ctx, domain.Rule{
		Name:           "Hourly Stale Export",
		Enabled:        true,
		TriggerKind:    domain.TriggerSchedule,
		WatchSourceID:  &ws.ID,
		CronExpression: "0 * * * *",
		Timezone:       "UTC",
		NextRunAt:      &dueSlot,
		Actions: []domain.RuleAction{{
			Name:      "Email Stale",
			Enabled:   true,
			ChannelID: ch.ID,
			TargetConfig: map[string]any{
				"to": []string{"ops@example.com"},
			},
			AttachmentRules: []domain.AttachmentRule{{
				Pattern:       "stale_*.csv",
				Required:      true,
				MaxAgeMinutes: 15,
			}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	planner := NewPlanner(st, reg, 3, clk, nil)
	planner.SetMetrics(metrics.New(st))
	planner.SetBlobVault(bs, att, sb, "http://watchpost.local", 24*time.Hour, 25<<20)

	var terminalEvents []notify.TerminalEvent
	planner.SetOnDeliveryTerminal(func(_ context.Context, ev notify.TerminalEvent) {
		terminalEvents = append(terminalEvents, ev)
	})

	sched := scheduler.NewService(st, clk, nil, func(ctx context.Context, rule domain.Rule, slot time.Time) error {
		_, err := planner.PlanForSchedule(ctx, rule, slot)
		return err
	})

	// 1. Tick fires both due scheduled rules: records failed deliveries, emits terminal alerts, and advances next_run_at.
	sched.Tick(ctx)

	if len(terminalEvents) != 2 {
		t.Fatalf("expected 2 terminal failure events, got %d: %+v", len(terminalEvents), terminalEvents)
	}
	codesByRule := map[string]string{}
	for _, ev := range terminalEvents {
		if ev.Status != domain.DeliveryFailed {
			t.Fatalf("expected DeliveryFailed terminal status, got %s", ev.Status)
		}
		codesByRule[ev.Delivery.Plan.RuleID] = ev.ErrorCode
	}
	if codesByRule[missingRule.ID] != domain.ErrCodeAttachmentMissing {
		t.Fatalf("expected missing rule to report %s, got %q", domain.ErrCodeAttachmentMissing, codesByRule[missingRule.ID])
	}
	if codesByRule[expiredRule.ID] != domain.ErrCodeAttachmentExpired {
		t.Fatalf("expected stale rule to report %s, got %q", domain.ErrCodeAttachmentExpired, codesByRule[expiredRule.ID])
	}

	// Both failed deliveries must be persisted in SQLite with CompletedAt set.
	missingDlvs, totalMissing, err := st.ListDeliveries(ctx, string(domain.DeliveryFailed), missingRule.ID, 10, 0)
	if err != nil || totalMissing != 1 || len(missingDlvs) != 1 {
		t.Fatalf("expected 1 failed delivery persisted for missingRule, got total=%d err=%v", totalMissing, err)
	}
	if missingDlvs[0].CompletedAt == nil {
		t.Fatalf("expected persisted failed delivery completed_at to be non-nil")
	}
	expiredDlvs, totalExpired, err := st.ListDeliveries(ctx, string(domain.DeliveryFailed), expiredRule.ID, 10, 0)
	if err != nil || totalExpired != 1 || len(expiredDlvs) != 1 {
		t.Fatalf("expected 1 failed delivery persisted for expiredRule, got total=%d err=%v", totalExpired, err)
	}
	if expiredDlvs[0].CompletedAt == nil {
		t.Fatalf("expected persisted expired delivery completed_at to be non-nil")
	}

	// Retrying enqueue-time attachment-missing/expired deliveries must be rejected (409 Conflict)
	// so operators cannot accidentally dispatch a 0-attachment notification bypassing required=true.
	for _, dlvID := range []string{missingDlvs[0].ID, expiredDlvs[0].ID} {
		retried, retryErr := st.RetryDeliveryNow(ctx, dlvID)
		if retried || retryErr == nil {
			t.Fatalf("expected RetryDeliveryNow(%s) to be rejected with conflict, got retried=%v err=%v", dlvID, retried, retryErr)
		}
		appErr, ok := domain.AsAppError(retryErr)
		if !ok || appErr.Code != domain.ErrCodeConflict {
			t.Fatalf("expected ERR_CONFLICT on RetryDeliveryNow(%s), got %v", dlvID, retryErr)
		}
	}

	// Defense-in-depth: WorkerPool.runPipeline must also refuse to dispatch a 0-attachment delivery
	// whose frozen plan requires an attachment.
	worker := NewWorkerPool(WorkerOptions{Store: st, Registry: reg, Clock: clk})
	if _, _, runErr := worker.runPipeline(ctx, missingDlvs[0], 1); runErr == nil {
		t.Fatalf("expected WorkerPool.runPipeline to reject 0-attachment delivery with required=true")
	} else if appErr, ok := domain.AsAppError(runErr); !ok || appErr.Code != domain.ErrCodeAttachmentMissing || appErr.Retryable {
		t.Fatalf("expected permanent ERR_ATTACHMENT_MISSING from worker guard, got %v", runErr)
	}

	// Both rules must advance next_run_at to 10:00 UTC (no 15s infinite retry loop)
	// and record consecutive_failures / last_run_at.
	expectedNext := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	for _, id := range []string{missingRule.ID, expiredRule.ID} {
		updated, err := st.GetRule(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if updated.NextRunAt == nil || !updated.NextRunAt.Equal(expectedNext) {
			t.Fatalf("rule %s next_run_at = %v, want %s", id, updated.NextRunAt, expectedNext)
		}
		if updated.ConsecutiveFailures != 1 || updated.LastRunAt == nil {
			t.Fatalf("rule %s expected consecutive_failures=1 and last_run_at!=nil, got failures=%d last_run_at=%v",
				id, updated.ConsecutiveFailures, updated.LastRunAt)
		}
	}

	// Advancing 20s and ticking again must not re-fire or emit duplicate alerts.
	clk.Advance(20 * time.Second)
	sched.Tick(ctx)
	if len(terminalEvents) != 2 {
		t.Fatalf("expected no duplicate alerts on subsequent 15s tick, got %d", len(terminalEvents))
	}

	// Direct idempotent replay of the same schedule slot must not duplicate delivery rows or alerts.
	replayCreated, err := planner.PlanForSchedule(ctx, missingRule, dueSlot)
	if err != nil {
		t.Fatalf("idempotent PlanForSchedule replay returned error: %v", err)
	}
	if len(replayCreated) != 0 || len(terminalEvents) != 2 {
		t.Fatalf("expected 0 new deliveries and 0 duplicate alerts on slot replay, got created=%d alerts=%d",
			len(replayCreated), len(terminalEvents))
	}
}

func TestPlanForFileWindowsBackslashAndTimezoneDatePlaceholders(t *testing.T) {
	ctx := context.Background()
	// 2026-12-31 18:30 UTC is 2027-01-01 02:30 in Asia/Shanghai.
	now := time.Date(2026, 12, 31, 18, 30, 0, 0, time.UTC)
	st, bs, reg, att, sb, watchDir, clk := setupQueueTestHarness(t, now)

	ws, err := st.CreateWatchSource(ctx, domain.WatchSource{
		Name:      "Windows Ops",
		Path:      watchDir,
		Recursive: true,
		Enabled:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "Webhook Sink",
		Category: domain.CategoryWebhook,
		Driver:   domain.DriverWebhook,
		Config:   map[string]any{"url": "http://127.0.0.1:9999/hook"},
		Enabled:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := st.CreateRule(ctx, domain.Rule{
		Name:          "Shanghai Deep Report",
		Enabled:       true,
		TriggerKind:   domain.TriggerFileChange,
		WatchSourceID: &ws.ID,
		PathPattern:   `ops\nested\deep\{YYYY}\{MM}\*.csv`,
		Timezone:      "Asia/Shanghai",
		Actions: []domain.RuleAction{{
			Name:      "Post Webhook",
			Enabled:   true,
			ChannelID: ch.ID,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	nestedDir := filepath.Join(watchDir, "ops", "nested", "deep", "2027", "01")
	if err := os.MkdirAll(nestedDir, 0o750); err != nil {
		t.Fatal(err)
	}
	csvPath := filepath.Join(nestedDir, "daily.csv")
	if err := os.WriteFile(csvPath, []byte("col1,col2\n1,2\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	planner := NewPlanner(st, reg, 3, clk, nil)
	planner.SetDefaultTimezone("Asia/Shanghai")
	planner.SetBlobVault(bs, att, sb, "http://watchpost.local", 24*time.Hour, 25<<20)

	matched, created, err := planner.PlanForFile(ctx, ws, domain.FileContext{
		Path:         csvPath,
		Root:         watchDir,
		RelativePath: "ops/nested/deep/2027/01/daily.csv",
		Name:         "daily.csv",
		Stem:         "daily",
		Ext:          ".csv",
		Size:         14,
		SizeHuman:    "14 B",
		SHA256:       "deadbeef",
		ModTime:      now,
		Event:        "created",
	})
	if err != nil {
		t.Fatalf("PlanForFile failed: %v", err)
	}
	if len(matched) != 1 || matched[0] != rule.ID || created != 1 {
		t.Fatalf("expected rule %s matched with 1 delivery, got matched=%v created=%d", rule.ID, matched, created)
	}
}

func TestWorkerDefaultEmailFallbackWhenTemplateSnapshotIsNil(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 8, 30, 0, 0, time.UTC)
	st, bs, reg, att, sb, watchDir, clk := setupQueueTestHarness(t, now)

	var mu sync.Mutex
	var capturedPayloads []map[string]any
	mailSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		capturedPayloads = append(capturedPayloads, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"resend-msg-1"}`))
	}))
	defer mailSrv.Close()

	ch, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "Resend Mail",
		Category: domain.CategoryEmail,
		Driver:   domain.DriverResend,
		Config: map[string]any{
			"api_key":      "re_test_123",
			"endpoint":     mailSrv.URL,
			"from_address": "noreply@example.com",
		},
		Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	csvPath := filepath.Join(watchDir, "sales_q4.csv")
	if err := os.WriteFile(csvPath, []byte("sku,qty\nA,10\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ruleWithFile, err := st.CreateRule(ctx, domain.Rule{
		Name:        "Quarterly Sales Dispatch",
		Enabled:     true,
		TriggerKind: domain.TriggerManual,
		Timezone:    "Asia/Shanghai",
		Actions: []domain.RuleAction{{
			Name:      "Send Email Without Template",
			Enabled:   true,
			ChannelID: ch.ID,
			// TemplateID intentionally nil!
			TargetConfig: map[string]any{
				"to":                    []string{"finance@example.com"},
				"include_download_link": true,
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	ruleNoFile, err := st.CreateRule(ctx, domain.Rule{
		Name:        "Daily Digest Ping",
		Enabled:     true,
		TriggerKind: domain.TriggerSchedule,
		Timezone:    "UTC",
		Actions: []domain.RuleAction{{
			Name:      "Ping",
			Enabled:   true,
			ChannelID: ch.ID,
			TargetConfig: map[string]any{
				"to": []string{"ops@example.com"},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	planner := NewPlanner(st, reg, 3, clk, nil)
	planner.SetBlobVault(bs, att, sb, "http://watchpost.local", 24*time.Hour, 25<<20)

	dlvs1, err := planner.EnqueueRule(ctx, ruleWithFile, domain.TriggerManual, &domain.FileContext{
		Path:         csvPath,
		Root:         watchDir,
		RelativePath: "sales_q4.csv",
		Name:         "sales_q4.csv",
		Stem:         "sales_q4",
		Ext:          ".csv",
		Size:         13,
		SizeHuman:    "13 B",
		ModTime:      now,
		Event:        "manual",
	}, nil, time.Time{})
	if err != nil || len(dlvs1) != 1 {
		t.Fatalf("EnqueueRule with file failed: len=%d err=%v", len(dlvs1), err)
	}

	dlvs2, err := planner.EnqueueRule(ctx, ruleNoFile, domain.TriggerSchedule, nil, nil, now)
	if err != nil || len(dlvs2) != 1 {
		t.Fatalf("EnqueueRule without file failed: len=%d err=%v", len(dlvs2), err)
	}

	wp := NewWorkerPool(WorkerOptions{
		Store:           st,
		Registry:        reg,
		Attachments:     att,
		Metrics:         metrics.New(st),
		Clock:           clk,
		DefaultFromAddr: "noreply@example.com",
		DefaultFromName: "Watchpost",
		WebOrigin:       "http://watchpost.local",
	})
	processed, err := wp.ProcessOnce(ctx)
	if err != nil || processed != 2 {
		t.Fatalf("expected 2 deliveries processed, got %d err=%v", processed, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(capturedPayloads) != 2 {
		t.Fatalf("expected 2 outbound emails, got %d", len(capturedPayloads))
	}

	// Verify email 1 (with attachment + download_url).
	p1 := capturedPayloads[0]
	subj1, _ := p1["subject"].(string)
	text1, _ := p1["text"].(string)
	html1, _ := p1["html"].(string)
	if subj1 != "[Watchpost] Quarterly Sales Dispatch — sales_q4.csv" {
		t.Fatalf("unexpected fallback subject with file: %q", subj1)
	}
	if !strings.Contains(text1, "Quarterly Sales Dispatch") ||
		!strings.Contains(text1, "sales_q4.csv") ||
		!strings.Contains(text1, "http://watchpost.local/d/wpd_") {
		t.Fatalf("fallback plain-text body missing expected summary/link: %s", text1)
	}
	if !strings.Contains(html1, "Quarterly Sales Dispatch") ||
		!strings.Contains(html1, "sales_q4.csv") ||
		!strings.Contains(html1, "http://watchpost.local/d/wpd_") {
		t.Fatalf("fallback HTML body missing expected summary/link: %s", html1)
	}

	// Verify persisted delivery record also saved RenderedSubject & RenderedBody.
	settled1, err := st.GetDelivery(ctx, dlvs1[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if settled1.RenderedSubject != subj1 || settled1.RenderedBody == "" {
		t.Fatalf("expected RenderedSubject and RenderedBody persisted on delivery, got subj=%q bodyLen=%d",
			settled1.RenderedSubject, len(settled1.RenderedBody))
	}

	// Verify email 2 (without file).
	p2 := capturedPayloads[1]
	subj2, _ := p2["subject"].(string)
	text2, _ := p2["text"].(string)
	html2, _ := p2["html"].(string)
	if subj2 != "[Watchpost] Daily Digest Ping" {
		t.Fatalf("unexpected fallback subject without file: %q", subj2)
	}
	if text2 == "" || html2 == "" || !strings.Contains(text2, "Trigger: schedule") {
		t.Fatalf("unexpected fallback body without file: text=%q htmlLen=%d", text2, len(html2))
	}
}

func TestShouldMintBuiltInDownloadLinkForIncludeDownloadLink(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	st, bs, reg, att, sb, watchDir, clk := setupQueueTestHarness(t, now)

	whCh, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "Webhook With Link",
		Category: domain.CategoryWebhook,
		Driver:   domain.DriverWebhook,
		Config:   map[string]any{"url": "http://127.0.0.1:9999/hook"},
		Enabled:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	discordCh, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "Discord With Link",
		Category: domain.CategoryIM,
		Driver:   domain.DriverDiscord,
		Config:   map[string]any{"webhook_url": "http://127.0.0.1:9999/discord"},
		Enabled:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	smtpCh, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "SMTP With Link",
		Category: domain.CategoryEmail,
		Driver:   domain.DriverSMTP,
		Config:   map[string]any{"host": "127.0.0.1", "port": 2525},
		Enabled:  true,
	})
	if err != nil {
		t.Fatal(err)
	}

	artifact := filepath.Join(watchDir, "bundle.zip")
	if err := os.WriteFile(artifact, []byte("zip-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	rule, err := st.CreateRule(ctx, domain.Rule{
		Name:        "Multi-Channel Built-in Links",
		Enabled:     true,
		TriggerKind: domain.TriggerManual,
		Actions: []domain.RuleAction{
			{
				Name:         "Webhook Link",
				Enabled:      true,
				ChannelID:    whCh.ID,
				TargetConfig: map[string]any{"include_download_link": true},
			},
			{
				Name:         "Webhook Default No Link",
				Enabled:      true,
				ChannelID:    whCh.ID,
				TargetConfig: map[string]any{},
			},
			{
				Name:         "Discord Link",
				Enabled:      true,
				ChannelID:    discordCh.ID,
				TargetConfig: map[string]any{"include_download_link": true},
			},
			{
				Name:         "Email Small File Explicit Link",
				Enabled:      true,
				ChannelID:    smtpCh.ID,
				TargetConfig: map[string]any{"to": []string{"a@example.com"}, "include_download_link": true},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	planner := NewPlanner(st, reg, 3, clk, nil)
	planner.SetBlobVault(bs, att, sb, "http://watchpost.local", 24*time.Hour, 25<<20)

	dlvs, err := planner.EnqueueRule(ctx, rule, domain.TriggerManual, &domain.FileContext{
		Path:         artifact,
		Root:         watchDir,
		RelativePath: "bundle.zip",
		Name:         "bundle.zip",
		Stem:         "bundle",
		Ext:          ".zip",
		Size:         9,
		ModTime:      now,
		Event:        "manual",
	}, nil, time.Time{})
	if err != nil || len(dlvs) != 4 {
		t.Fatalf("expected 4 deliveries enqueued, got %d err=%v", len(dlvs), err)
	}

	// Actions 0 (webhook+true), 2 (discord+true), 3 (smtp+true) must have /d/wpd_ download URLs; Action 1 (webhook default) must not.
	for idx, wantLink := range []bool{true, false, true, true} {
		if len(dlvs[idx].Attachments) != 1 {
			t.Fatalf("action %d expected 1 attachment, got %d", idx, len(dlvs[idx].Attachments))
		}
		gotURL := dlvs[idx].Attachments[0].DownloadURL
		hasLink := strings.HasPrefix(gotURL, "http://watchpost.local/d/wpd_")
		if hasLink != wantLink {
			t.Fatalf("action %d (%s) DownloadURL = %q, wantLink=%v", idx, dlvs[idx].Plan.ActionName, gotURL, wantLink)
		}
	}
}
