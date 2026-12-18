package store

import (
	"context"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
)

func TestAnalyticsAggregatesDeliveriesAndEvents(t *testing.T) {
	now := time.Date(2026, 11, 23, 14, 30, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)
	st := openTestStore(t, clk)
	ctx := context.Background()

	// Seed a watch source so file_events foreign key is satisfied.
	ws, err := st.CreateWatchSource(ctx, domain.WatchSource{
		Name:          "Reports",
		Path:          "./watch/reports",
		Recursive:     true,
		IncludeGlobs:  []string{"*"},
		Events:        []string{"create"},
		SettleSeconds: 1,
		Enabled:       true,
	})
	if err != nil {
		t.Fatalf("create watch source: %v", err)
	}

	// Enqueue & complete one delivery, leave one pending.
	d1, _, err := st.EnqueueDelivery(ctx, domain.Delivery{
		ChannelCategory: domain.CategoryEmail,
		ChannelDriver:   domain.DriverSMTP,
		ChannelName:     "Primary SMTP",
		TriggerKind:     domain.TriggerFileChange,
		IdempotencyKey:  "k-analytics-1",
		MaxAttempts:     3,
	})
	if err != nil {
		t.Fatalf("enqueue d1: %v", err)
	}
	claimed, err := st.ClaimNextBatch(ctx, "worker-1", 5, time.Minute)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim batch: %v (len=%d)", err, len(claimed))
	}
	ok, err := st.CompleteDelivery(ctx, d1.ID, "worker-1", CompletionPayload{
		RenderedSubject: "Report",
		RenderedBody:    "Ready",
		Attempt: domain.DeliveryAttempt{
			ID:            domain.NewID("att"),
			DeliveryID:    d1.ID,
			AttemptNumber: 1,
			ChannelDriver: domain.DriverSMTP,
			ChannelName:   "Primary SMTP",
			Status:        "succeeded",
			DurationMS:    142,
			StartedAt:     now.Add(-200 * time.Millisecond),
			FinishedAt:    now,
		},
	})
	if err != nil || !ok {
		t.Fatalf("complete d1: %v (ok=%v)", err, ok)
	}

	_, _, err = st.EnqueueDelivery(ctx, domain.Delivery{
		ChannelCategory: domain.CategoryWebhook,
		ChannelDriver:   domain.DriverWebhook,
		ChannelName:     "Ops Hook",
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  "k-analytics-2",
		MaxAttempts:     3,
	})
	if err != nil {
		t.Fatalf("enqueue d2: %v", err)
	}

	// Record matched and unmatched file events.
	if _, err := st.RecordFileEvent(ctx, domain.FileEvent{
		WatchSourceID:     ws.ID,
		EventType:         "create",
		Path:              "./watch/reports/a.pdf",
		RelativePath:      "a.pdf",
		Size:              2048,
		MatchedRuleIDs:    []string{"rul_1"},
		DeliveriesCreated: 1,
	}); err != nil {
		t.Fatalf("record matched event: %v", err)
	}
	if _, err := st.RecordFileEvent(ctx, domain.FileEvent{
		WatchSourceID:     ws.ID,
		EventType:         "write",
		Path:              "./watch/reports/tmp.log",
		RelativePath:      "tmp.log",
		Size:              512,
		MatchedRuleIDs:    nil,
		DeliveriesCreated: 0,
	}); err != nil {
		t.Fatalf("record unmatched event: %v", err)
	}

	snap24, err := st.Analytics(ctx, "24h")
	if err != nil {
		t.Fatalf("analytics 24h: %v", err)
	}
	if len(snap24.DeliverySeries) != 24 || len(snap24.EventSeries) != 24 {
		t.Fatalf("expected 24 buckets, got deliveries=%d events=%d", len(snap24.DeliverySeries), len(snap24.EventSeries))
	}
	if snap24.Summary.TotalDeliveries != 2 || snap24.Summary.Succeeded != 1 || snap24.Summary.Pending != 1 {
		t.Fatalf("unexpected delivery summary: %+v", snap24.Summary)
	}
	if snap24.Summary.AvgDurationMS != 142 || snap24.Summary.P95DurationMS != 142 {
		t.Fatalf("unexpected duration summary: avg=%d p95=%d", snap24.Summary.AvgDurationMS, snap24.Summary.P95DurationMS)
	}
	if snap24.Summary.TotalEvents != 2 || snap24.Summary.MatchedEvents != 1 || snap24.Summary.UnmatchedEvents != 1 {
		t.Fatalf("unexpected event summary: %+v", snap24.Summary)
	}
	if len(snap24.ByDriver) != 2 {
		t.Fatalf("expected 2 drivers, got %d", len(snap24.ByDriver))
	}

	snap7d, err := st.Analytics(ctx, "7d")
	if err != nil {
		t.Fatalf("analytics 7d: %v", err)
	}
	if len(snap7d.DeliverySeries) != 7 || snap7d.Summary.TotalDeliveries != 2 {
		t.Fatalf("unexpected 7d snapshot: buckets=%d total=%d", len(snap7d.DeliverySeries), snap7d.Summary.TotalDeliveries)
	}
}
