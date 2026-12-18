package store

import (
	"context"
	"sort"
	"time"
)

// AnalyticsWindowBucket represents a single time bucket of delivery volume.
type DeliveryTimeBucket struct {
	Timestamp time.Time `json:"timestamp"`
	Succeeded int       `json:"succeeded"`
	Failed    int       `json:"failed"`
	Pending   int       `json:"pending"`
	Total     int       `json:"total"`
}

// EventTimeBucket represents a single time bucket of observed file events.
type EventTimeBucket struct {
	Timestamp  time.Time `json:"timestamp"`
	Matched    int       `json:"matched"`
	Unmatched  int       `json:"unmatched"`
	TotalBytes int64     `json:"total_bytes"`
}

// DriverBreakdown summarizes delivery outcomes and average attempt latency per driver.
type DriverBreakdown struct {
	Driver        string `json:"driver"`
	Category      string `json:"category"`
	Succeeded     int    `json:"succeeded"`
	Failed        int    `json:"failed"`
	Pending       int    `json:"pending"`
	Total         int    `json:"total"`
	AvgDurationMS int64  `json:"avg_duration_ms"`
}

// CategoryBreakdown summarizes delivery outcomes grouped by channel category.
type CategoryBreakdown struct {
	Category  string `json:"category"`
	Succeeded int    `json:"succeeded"`
	Failed    int    `json:"failed"`
	Total     int    `json:"total"`
}

// AnalyticsSummary provides headline KPI metrics over the selected window.
type AnalyticsSummary struct {
	TotalDeliveries int     `json:"total_deliveries"`
	Succeeded       int     `json:"succeeded"`
	Failed          int     `json:"failed"`
	Pending         int     `json:"pending"`
	Running         int     `json:"running"`
	Canceled        int     `json:"canceled"`
	SuccessRate     float64 `json:"success_rate"`
	AvgDurationMS   int64   `json:"avg_duration_ms"`
	P95DurationMS   int64   `json:"p95_duration_ms"`
	TotalEvents     int     `json:"total_events"`
	MatchedEvents   int     `json:"matched_events"`
	UnmatchedEvents int     `json:"unmatched_events"`
}

// AnalyticsSnapshot is the full telemetry payload powering console charts.
type AnalyticsSnapshot struct {
	Window         string               `json:"window"`
	GeneratedAt    time.Time            `json:"generated_at"`
	Summary        AnalyticsSummary     `json:"summary"`
	DeliverySeries []DeliveryTimeBucket `json:"delivery_series"`
	EventSeries    []EventTimeBucket    `json:"event_series"`
	ByDriver       []DriverBreakdown    `json:"by_driver"`
	ByCategory     []CategoryBreakdown  `json:"by_category"`
}

// Analytics aggregates delivery, attempt, and file-event telemetry over the requested window ("24h" or "7d").
func (s *Store) Analytics(ctx context.Context, window string) (AnalyticsSnapshot, error) {
	now := s.clock.Now().UTC()
	var (
		bucketCount int
		step        time.Duration
		start       time.Time
	)
	if window == "7d" {
		window = "7d"
		bucketCount = 7
		step = 24 * time.Hour
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		start = today.Add(-time.Duration(bucketCount-1) * step)
	} else {
		window = "24h"
		bucketCount = 24
		step = time.Hour
		thisHour := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, time.UTC)
		start = thisHour.Add(-time.Duration(bucketCount-1) * step)
	}

	deliveryBuckets := make([]DeliveryTimeBucket, bucketCount)
	eventBuckets := make([]EventTimeBucket, bucketCount)
	for i := range bucketCount {
		ts := start.Add(time.Duration(i) * step)
		deliveryBuckets[i] = DeliveryTimeBucket{Timestamp: ts}
		eventBuckets[i] = EventTimeBucket{Timestamp: ts}
	}

	bucketIndex := func(t time.Time) int {
		if t.Before(start) {
			return -1
		}
		idx := int(t.Sub(start) / step)
		if idx >= bucketCount {
			return bucketCount - 1
		}
		return idx
	}

	snap := AnalyticsSnapshot{
		Window:         window,
		GeneratedAt:    now,
		DeliverySeries: deliveryBuckets,
		EventSeries:    eventBuckets,
		ByDriver:       make([]DriverBreakdown, 0),
		ByCategory:     make([]CategoryBreakdown, 0),
	}

	startStr := formatTime(start)
	driverMap := make(map[string]*DriverBreakdown)
	catMap := make(map[string]*CategoryBreakdown)

	// 1. Aggregate deliveries inside window.
	dRows, err := s.readDB.QueryContext(ctx, `
		SELECT status, channel_driver, channel_category, created_at
		FROM deliveries
		WHERE created_at >= ?
	`, startStr)
	if err != nil {
		return snap, err
	}
	defer func() { _ = dRows.Close() }()

	for dRows.Next() {
		var status, driver, category, createdRaw string
		if scanErr := dRows.Scan(&status, &driver, &category, &createdRaw); scanErr != nil {
			return snap, scanErr
		}
		createdAt := parseTime(createdRaw).UTC()
		snap.Summary.TotalDeliveries++

		switch status {
		case "succeeded":
			snap.Summary.Succeeded++
		case "failed":
			snap.Summary.Failed++
		case "pending":
			snap.Summary.Pending++
		case "running":
			snap.Summary.Running++
		case "canceled":
			snap.Summary.Canceled++
		}

		if idx := bucketIndex(createdAt); idx >= 0 {
			b := &snap.DeliverySeries[idx]
			b.Total++
			switch status {
			case "succeeded":
				b.Succeeded++
			case "failed":
				b.Failed++
			default:
				b.Pending++
			}
		}

		if driver != "" {
			db, ok := driverMap[driver]
			if !ok {
				db = &DriverBreakdown{Driver: driver, Category: category}
				driverMap[driver] = db
			}
			db.Total++
			switch status {
			case "succeeded":
				db.Succeeded++
			case "failed":
				db.Failed++
			default:
				db.Pending++
			}
		}

		if category != "" {
			cb, ok := catMap[category]
			if !ok {
				cb = &CategoryBreakdown{Category: category}
				catMap[category] = cb
			}
			cb.Total++
			switch status {
			case "succeeded":
				cb.Succeeded++
			case "failed":
				cb.Failed++
			}
		}
	}
	if err := dRows.Err(); err != nil {
		return snap, err
	}

	terminal := snap.Summary.Succeeded + snap.Summary.Failed
	if terminal > 0 {
		snap.Summary.SuccessRate = float64(snap.Summary.Succeeded) * 100.0 / float64(terminal)
	}

	// 2. Aggregate attempt latencies inside window.
	aRows, err := s.readDB.QueryContext(ctx, `
		SELECT channel_driver, duration_ms
		FROM delivery_attempts
		WHERE started_at >= ?
	`, startStr)
	if err != nil {
		return snap, err
	}
	defer func() { _ = aRows.Close() }()

	durations := make([]int64, 0, 64)
	driverDurSum := make(map[string]int64)
	driverDurCount := make(map[string]int64)
	var totalDur int64

	for aRows.Next() {
		var driver string
		var dur int64
		if scanErr := aRows.Scan(&driver, &dur); scanErr != nil {
			return snap, scanErr
		}
		if dur < 0 {
			dur = 0
		}
		durations = append(durations, dur)
		totalDur += dur
		if driver != "" {
			driverDurSum[driver] += dur
			driverDurCount[driver]++
		}
	}
	if err := aRows.Err(); err != nil {
		return snap, err
	}

	if len(durations) > 0 {
		snap.Summary.AvgDurationMS = totalDur / int64(len(durations))
		sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
		p95Idx := int(float64(len(durations)-1) * 0.95)
		snap.Summary.P95DurationMS = durations[p95Idx]
	}

	for drv, entry := range driverMap {
		if cnt := driverDurCount[drv]; cnt > 0 {
			entry.AvgDurationMS = driverDurSum[drv] / cnt
		}
		snap.ByDriver = append(snap.ByDriver, *entry)
	}
	sort.Slice(snap.ByDriver, func(i, j int) bool {
		if snap.ByDriver[i].Total != snap.ByDriver[j].Total {
			return snap.ByDriver[i].Total > snap.ByDriver[j].Total
		}
		return snap.ByDriver[i].Driver < snap.ByDriver[j].Driver
	})

	for _, entry := range catMap {
		snap.ByCategory = append(snap.ByCategory, *entry)
	}
	sort.Slice(snap.ByCategory, func(i, j int) bool {
		if snap.ByCategory[i].Total != snap.ByCategory[j].Total {
			return snap.ByCategory[i].Total > snap.ByCategory[j].Total
		}
		return snap.ByCategory[i].Category < snap.ByCategory[j].Category
	})

	// 3. Aggregate file events inside window.
	eRows, err := s.readDB.QueryContext(ctx, `
		SELECT size, matched_rule_ids_json, created_at
		FROM file_events
		WHERE created_at >= ?
	`, startStr)
	if err != nil {
		return snap, err
	}
	defer func() { _ = eRows.Close() }()

	for eRows.Next() {
		var size int64
		var matchedJSON, createdRaw string
		if scanErr := eRows.Scan(&size, &matchedJSON, &createdRaw); scanErr != nil {
			return snap, scanErr
		}
		createdAt := parseTime(createdRaw).UTC()
		matchedIDs := unmarshalJSON(matchedJSON, []string{})
		isMatched := len(matchedIDs) > 0

		snap.Summary.TotalEvents++
		if isMatched {
			snap.Summary.MatchedEvents++
		} else {
			snap.Summary.UnmatchedEvents++
		}

		if idx := bucketIndex(createdAt); idx >= 0 {
			b := &snap.EventSeries[idx]
			b.TotalBytes += size
			if isMatched {
				b.Matched++
			} else {
				b.Unmatched++
			}
		}
	}
	if err := eRows.Err(); err != nil {
		return snap, err
	}

	return snap, nil
}
