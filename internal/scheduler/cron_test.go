package scheduler

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/store"
)

func TestValidateCronTimezoneAware(t *testing.T) {
	// 2026-11-23 00:00:00 UTC is 08:00:00 Asia/Shanghai.
	// A 09:00 Asia/Shanghai cron should fire at 01:00:00 UTC.
	ref := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	runs, err := ValidateCron("0 9 * * *", "Asia/Shanghai", ref, 2)
	if err != nil {
		t.Fatalf("ValidateCron failed: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("expected 2 runs, got %d", len(runs))
	}
	expected := time.Date(2026, 11, 23, 1, 0, 0, 0, time.UTC)
	if !runs[0].Equal(expected) {
		t.Fatalf("expected first run %s, got %s", expected, runs[0])
	}

	if _, err := ValidateCron("bad cron", "UTC", ref, 1); err == nil {
		t.Fatal("expected invalid cron error")
	}
	if _, err := ValidateCron("0 9 * * *", "Invalid/Zone", ref, 1); err == nil {
		t.Fatal("expected invalid timezone error")
	}
}

func TestCronSchedulerDoesNotAdvanceOnTransientError(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(t.TempDir(), "cron.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	ch, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "SMTP",
		Category: domain.CategoryEmail,
		Driver:   domain.DriverSMTP,
		Enabled:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	dueAt := now.Add(-1 * time.Minute)
	rule, err := st.CreateRule(ctx, domain.Rule{
		Name:           "Hourly",
		Enabled:        true,
		TriggerKind:    domain.TriggerSchedule,
		CronExpression: "0 * * * *",
		Timezone:       "UTC",
		NextRunAt:      &dueAt,
		Actions:        []domain.RuleAction{{Name: "Send", Enabled: true, ChannelID: ch.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}

	failNext := true
	calls := 0
	svc := NewService(st, clk, nil, func(_ context.Context, _ domain.Rule, _ time.Time) error {
		calls++
		if failNext {
			return errors.New("transient sqlite busy")
		}
		return nil
	})

	// 1. Transient failure MUST NOT advance next_run_at.
	svc.Tick(ctx)
	r1, _ := st.GetRule(ctx, rule.ID)
	if calls != 1 || r1.NextRunAt == nil || !r1.NextRunAt.Equal(dueAt) {
		t.Fatalf("expected next_run_at unchanged on error, calls=%d next=%v", calls, r1.NextRunAt)
	}

	// 2. Within 15s retry guard, Tick must not hot-loop.
	clk.Advance(5 * time.Second)
	svc.Tick(ctx)
	if calls != 1 {
		t.Fatalf("expected 15s retry guard to suppress immediate retry, got calls=%d", calls)
	}

	// 3. After 15s guard passes and onDue succeeds, next_run_at advances past now.
	failNext = false
	clk.Advance(15 * time.Second)
	svc.Tick(ctx)
	r2, _ := st.GetRule(ctx, rule.ID)
	if calls != 2 || r2.NextRunAt == nil || !r2.NextRunAt.After(clk.Now()) {
		t.Fatalf("expected next_run_at advanced after success, calls=%d next=%v", calls, r2.NextRunAt)
	}
}

func TestCronSchedulerAdvancesOnNonRetryableDomainError(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(t.TempDir(), "cron-perm.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	ch, err := st.CreateChannel(ctx, domain.Channel{
		Name:     "SMTP",
		Category: domain.CategoryEmail,
		Driver:   domain.DriverSMTP,
		Enabled:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	dueAt := now.Add(-1 * time.Minute)
	rule, err := st.CreateRule(ctx, domain.Rule{
		Name:           "Hourly Missing Report",
		Enabled:        true,
		TriggerKind:    domain.TriggerSchedule,
		CronExpression: "0 * * * *",
		Timezone:       "Asia/Shanghai",
		NextRunAt:      &dueAt,
		Actions:        []domain.RuleAction{{Name: "Send", Enabled: true, ChannelID: ch.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}

	var retErr error
	calls := 0
	svc := NewService(st, clk, nil, func(_ context.Context, _ domain.Rule, _ time.Time) error {
		calls++
		return retErr
	})

	// 1. Retryable domain error MUST hold next_run_at and engage the 15s retry guard.
	retErr = domain.TransientDeliveryError("temporary upstream outage", nil, nil)
	svc.Tick(ctx)
	r1, _ := st.GetRule(ctx, rule.ID)
	if calls != 1 || r1.NextRunAt == nil || !r1.NextRunAt.Equal(dueAt) {
		t.Fatalf("expected retryable domain error to preserve next_run_at, calls=%d next=%v", calls, r1.NextRunAt)
	}

	// 2. Non-retryable domain error (e.g. ERR_ATTACHMENT_MISSING / ERR_ATTACHMENT_EXPIRED)
	// MUST advance next_run_at to the next cron slot instead of looping every 15s forever.
	clk.Advance(20 * time.Second)
	retErr = domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing, "required attachment missing", nil, nil)
	svc.Tick(ctx)
	r2, _ := st.GetRule(ctx, rule.ID)
	expectedNext := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if calls != 2 || r2.NextRunAt == nil || !r2.NextRunAt.Equal(expectedNext) {
		t.Fatalf("expected permanent domain error to advance next_run_at to %s, got calls=%d next=%v", expectedNext, calls, r2.NextRunAt)
	}

	// 3. Subsequent ticks 15s later MUST NOT re-trigger until the next cron slot arrives.
	clk.Advance(20 * time.Second)
	svc.Tick(ctx)
	if calls != 2 {
		t.Fatalf("expected no 15s retry loop after permanent error advanced next_run_at, got calls=%d", calls)
	}
}
