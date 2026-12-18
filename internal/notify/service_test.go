package notify_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/channels"
	"github.com/T4HD3R/watchpost/internal/channels/im"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/notify"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

func TestBypassNotificationsDedupeAndSelfLoopGuard(t *testing.T) {
	ctx := context.Background()
	clk := domain.NewFakeClock(time.Date(2026, 11, 23, 14, 0, 0, 0, time.UTC))

	st, err := store.Open(ctx, store.Options{
		Path:  filepath.Join(t.TempDir(), "notify.sqlite3"),
		Clock: clk,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	key := make([]byte, 32)
	cipher, err := security.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	reg := channels.NewRegistry(st, cipher, clk)
	im.RegisterAll(reg, security.NewSSRFPolicy(true, nil), clk, "1.0.0-test")

	encCfg, err := cipher.EncryptConfig(map[string]any{"webhook_url": srv.URL}, []string{"webhook_url", "bot_token"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	alertCh, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "Ops Slack",
		Category: domain.CategoryIM,
		Driver:   domain.DriverSlack,
		Enabled:  true,
		Config:   encCfg,
	})
	if err != nil {
		t.Fatal(err)
	}

	svc := notify.NewService(notify.Options{
		Store:    st,
		Registry: reg,
		Cipher:   cipher,
		Clock:    clk,
	})
	_, err = svc.SaveSettings(ctx, domain.NotificationSettings{
		Enabled:             true,
		ChannelIDs:          []string{alertCh.ID},
		OnDeliveryFailed:    true,
		OnRuleAutoPaused:    true,
		DedupeWindowSeconds: 300,
	})
	if err != nil {
		t.Fatal(err)
	}

	ev := notify.TerminalEvent{
		Delivery: domain.Delivery{
			ID: "dlv_1",
			Plan: domain.DeliveryPlan{
				RuleID:   "rul_1",
				RuleName: "Invoice Sync",
			},
		},
		ChannelID:     "chn_other",
		ChannelName:   "SMTP",
		ChannelDriver: domain.DriverSMTP,
		Status:        domain.DeliveryFailed,
		ErrorCode:     domain.ErrCodeDeliveryPermanent,
		ErrorMessage:  "550 mailbox unavailable",
	}

	// First alert sends.
	svc.NotifyDeliveryTerminal(ctx, ev)
	if calls.Load() != 1 {
		t.Fatalf("expected 1 alert call, got %d", calls.Load())
	}

	// Duplicate within 300s is suppressed.
	clk.Advance(120 * time.Second)
	svc.NotifyDeliveryTerminal(ctx, ev)
	if calls.Load() != 1 {
		t.Fatalf("expected dedupe suppression within 300s, got %d calls", calls.Load())
	}

	// After 300s passes, alert sends again.
	clk.Advance(200 * time.Second)
	svc.NotifyDeliveryTerminal(ctx, ev)
	if calls.Load() != 2 {
		t.Fatalf("expected second alert after dedupe window, got %d", calls.Load())
	}

	// Self-loop guard: if the failing channel IS alertCh, skip alerting itself.
	selfEv := ev
	selfEv.ChannelID = alertCh.ID
	selfEv.ErrorCode = "ERR_SELF"
	svc.NotifyDeliveryTerminal(ctx, selfEv)
	if calls.Load() != 2 {
		t.Fatalf("expected self-loop alert to be skipped, got %d calls", calls.Load())
	}

	// Auto-pause alert fans out independently.
	svc.NotifyAutoPause(ctx, store.AutoPauseTransition{
		Triggered:           true,
		RuleID:              "rul_1",
		RuleName:            "Invoice Sync",
		ConsecutiveFailures: 3,
		Threshold:           3,
		Reason:              "550 mailbox unavailable",
		CanceledDeliveries:  2,
	})
	if calls.Load() != 3 {
		t.Fatalf("expected auto-pause alert to fire, got %d", calls.Load())
	}
}
