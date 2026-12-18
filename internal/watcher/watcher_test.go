package watcher

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/blob"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

func TestMatchingAndRenameMapping(t *testing.T) {
	if !MatchSourceFilters("reports/daily.csv", []string{"*.csv"}, []string{"*.tmp"}, true) {
		t.Fatal("expected csv to match")
	}
	if MatchSourceFilters("reports/.hidden.csv", []string{"*.csv"}, nil, true) {
		t.Fatal("expected hidden file to be excluded")
	}
	if MatchSourceFilters("reports/daily.tmp", []string{"*"}, []string{"*.tmp"}, true) {
		t.Fatal("expected excluded glob to reject file")
	}

	ref := time.Date(2026, 11, 23, 0, 30, 0, 0, time.UTC) // 08:30 in Asia/Shanghai
	got, err := RenameFilename(
		"report_20261123_v3_FINAL.xlsx",
		`^report_(?P<day>\d{8})_.*(\.xlsx)$`,
		"Daily-Sales-{day}{2}",
		ref,
		"Asia/Shanghai",
	)
	if err != nil {
		t.Fatalf("RenameFilename failed: %v", err)
	}
	if got != "Daily-Sales-20261123.xlsx" {
		t.Fatalf("unexpected renamed filename: %s", got)
	}

	// Prefix replacement (re.sub semantics preserves unmatched suffix).
	prefixGot, err := RenameFilename("daily_revenue.csv", `^daily_`, "report_{date:%Y%m%d}_", ref, "Asia/Shanghai")
	if err != nil {
		t.Fatalf("prefix RenameFilename failed: %v", err)
	}
	if prefixGot != "report_20261123_revenue.csv" {
		t.Fatalf("unexpected prefix rename: %s", prefixGot)
	}

	// Invalid date placeholder rejected.
	if err := ValidateDatePlaceholders("{dates}.csv"); err == nil {
		t.Fatal("expected invalid date placeholder error")
	}
}

func TestAttachmentResolverLatestFreshnessAndSandbox(t *testing.T) {
	root := t.TempDir()
	snaps := t.TempDir()
	outside := t.TempDir()

	clk := domain.NewFakeClock(time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC))
	sb, err := security.NewPathSandbox([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	resolver := NewAttachmentResolver(sb, snaps, 1024*1024, clk)

	oldFile := filepath.Join(root, "report_20261122.csv")
	newFile := filepath.Join(root, "report_20261123.csv")
	secretFile := filepath.Join(outside, "secret.env")

	_ = os.WriteFile(oldFile, []byte("old-data"), 0o600)
	_ = os.WriteFile(newFile, []byte("fresh-data"), 0o600)
	_ = os.WriteFile(secretFile, []byte("SECRET=1"), 0o600)

	// Set mtime: oldFile = 2 hours ago, newFile = 5 minutes ago.
	_ = os.Chtimes(oldFile, clk.Now().Add(-2*time.Hour), clk.Now().Add(-2*time.Hour))
	_ = os.Chtimes(newFile, clk.Now().Add(-5*time.Minute), clk.Now().Add(-5*time.Minute))

	out, err := resolver.Resolve("dlv_1", []domain.AttachmentRule{
		{
			Pattern:       "report_*.csv",
			RenamePattern: `^report_(\d{8})\.csv$`,
			RenameReplace: "summary-{1}.csv",
			Required:      true,
			LatestOnly:    true,
			MaxAgeMinutes: 60,
		},
	}, &domain.FileContext{Root: root}, "UTC")
	if err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if len(out.Records) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(out.Records))
	}
	if out.Records[0].DeliveredName != "summary-20261123.csv" {
		t.Fatalf("unexpected delivered name: %s", out.Records[0].DeliveredName)
	}
	if len(out.Warnings) != 1 {
		t.Fatalf("expected 1 stale warning, got %v", out.Warnings)
	}

	// Sandbox escape via attachment rule must be rejected.
	_, err = resolver.Resolve("dlv_2", []domain.AttachmentRule{
		{Pattern: secretFile, Required: true},
	}, nil, "UTC")
	if err == nil {
		t.Fatal("expected sandbox error for outside attachment")
	}
	if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.ErrCodePathOutsideSandbox {
		t.Fatalf("expected ERR_PATH_OUTSIDE_SANDBOX, got %v", err)
	}
}

func TestUnifiedGlobDateTokensAndRecursiveBlobs(t *testing.T) {
	ctx := context.Background()
	ref := time.Date(2026, 11, 23, 0, 30, 0, 0, time.UTC) // 2026-11-23 08:30:00 in Asia/Shanghai

	expanded, err := ExpandDatePlaceholders("exports/{YYYY}/{MM}/{DD}/report_{YY}{MM}{DD}_{HH}{mm}{ss}.csv", ref, "Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	if expanded != "exports/2026/11/23/report_261123_083000.csv" {
		t.Fatalf("unexpected date token expansion: %q", expanded)
	}

	// Unified MatchRulePattern: glob, **, regex:, and legacy regex.
	cases := []struct {
		pattern string
		relPath string
		want    bool
	}{
		{"", "anything.txt", true},
		{"*", "a/b/c.pdf", true},
		{"*.pdf", "reports/q4.pdf", true},
		{"*.pdf", "reports/q4.csv", false},
		{"reports/**/*.xlsx", "reports/2026/11/sales.xlsx", true},
		{"reports/**/*.xlsx", "other/2026/11/sales.xlsx", false},
		{"regex:^inv_\\d+\\.csv$", "inv_2026.csv", true},
		{`.*\.csv$`, "nested/daily.csv", true},
	}
	for _, tc := range cases {
		got, matchErr := MatchRulePattern(tc.pattern, tc.relPath)
		if matchErr != nil || got != tc.want {
			t.Fatalf("MatchRulePattern(%q, %q) = (%v, %v), want %v", tc.pattern, tc.relPath, got, matchErr, tc.want)
		}
	}

	// Recursive "**" glob + ResolveToBlobs into CAS Blob Vault.
	base := t.TempDir()
	root := filepath.Join(base, "watch")
	nested := filepath.Join(root, "reports", "2026", "11")
	_ = os.MkdirAll(nested, 0o750)
	f1 := filepath.Join(nested, "sales.xlsx")
	_ = os.WriteFile(f1, []byte("xlsx-bytes"), 0o600)

	clk := domain.NewFakeClock(ref)
	st, err := store.Open(ctx, store.Options{Path: filepath.Join(base, "w.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	bs, err := blob.NewStore(filepath.Join(base, "blobs"), "", st, 10<<20, clk)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := security.NewPathSandbox([]string{root}, filepath.Join(base, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	resolver := NewAttachmentResolver(sb, "", 1024*1024, clk)
	out, err := resolver.ResolveToBlobs(ctx, bs, []domain.AttachmentRule{
		{Pattern: "reports/**/*.xlsx", Required: true},
	}, &domain.FileContext{Root: root}, "UTC", 0)
	if err != nil || len(out.Records) != 1 || out.Records[0].BlobSHA256 == "" {
		t.Fatalf("ResolveToBlobs with ** failed: out=%+v err=%v", out, err)
	}
}

func TestPersistentWatermarkCatchUpAndRestartDedupe(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(start)

	base := t.TempDir()
	watchDir := filepath.Join(base, "watch")
	_ = os.MkdirAll(watchDir, 0o750)

	// Pre-existing historical file created BEFORE WatchSource creation.
	histFile := filepath.Join(watchDir, "historical.csv")
	_ = os.WriteFile(histFile, []byte("old"), 0o600)
	_ = os.Chtimes(histFile, start.Add(-24*time.Hour), start.Add(-24*time.Hour))

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(base, "watcher.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	src, err := st.CreateWatchSource(ctx, domain.WatchSource{
		Name:          "Reports",
		Path:          watchDir,
		IncludeGlobs:  []string{"*.csv"},
		Events:        []string{"created", "modified", "deleted"}, // legacy "deleted" normalized out
		SettleSeconds: 0,                                          // triggers DefaultSettleSeconds fallback
		Enabled:       true,
	})
	if err != nil {
		t.Fatal(err)
	}

	sb, err := security.NewPathSandbox([]string{watchDir})
	if err != nil {
		t.Fatal(err)
	}

	var observed []string
	svc := NewService(ServiceOptions{
		Store:                st,
		Sandbox:              sb,
		Clock:                clk,
		Backend:              "polling",
		DefaultSettleSeconds: 2,
		OnFile: func(_ context.Context, _ domain.WatchSource, fc domain.FileContext) ([]string, int, error) {
			observed = append(observed, fc.Event+":"+fc.RelativePath)
			return nil, 0, nil
		},
	})

	// 1. First scan baselines historical.csv silently (0 dispatched).
	n1, err := svc.ReconcileSourcePersistent(ctx, src.ID)
	if err != nil || n1 != 0 || len(observed) != 0 {
		t.Fatalf("expected first scan to baseline historical file silently, n1=%d observed=%v err=%v", n1, observed, err)
	}

	// 2. Simulate 48-hour downtime during which a new file arrives and settles.
	downtimeFile := filepath.Join(watchDir, "downtime.csv")
	_ = os.WriteFile(downtimeFile, []byte("new-data"), 0o600)
	_ = os.Chtimes(downtimeFile, start.Add(12*time.Hour), start.Add(12*time.Hour))
	clk.Advance(48 * time.Hour)

	// New service instance simulates full process restart.
	svc2 := NewService(ServiceOptions{
		Store:                st,
		Sandbox:              sb,
		Clock:                clk,
		Backend:              "polling",
		DefaultSettleSeconds: 2,
		OnFile: func(_ context.Context, _ domain.WatchSource, fc domain.FileContext) ([]string, int, error) {
			observed = append(observed, fc.Event+":"+fc.RelativePath)
			return nil, 0, nil
		},
	})
	n2, err := svc2.ReconcileSourcePersistent(ctx, src.ID)
	if err != nil || n2 != 1 || len(observed) != 1 || observed[0] != "created:downtime.csv" {
		t.Fatalf("expected downtime catch-up for downtime.csv only, n2=%d observed=%v err=%v", n2, observed, err)
	}

	// 3. Reconciling again produces ZERO duplicate events.
	n3, err := svc2.ReconcileSourcePersistent(ctx, src.ID)
	if err != nil || n3 != 0 || len(observed) != 1 {
		t.Fatalf("expected 0 duplicates on repeat reconcile, n3=%d observed=%v err=%v", n3, observed, err)
	}

	// 4. Modifying downtime.csv dispatches "modified".
	_ = os.WriteFile(downtimeFile, []byte("modified-content-longer"), 0o600)
	_ = os.Chtimes(downtimeFile, clk.Now().Add(-10*time.Second), clk.Now().Add(-10*time.Second))
	n4, err := svc2.ReconcileSourcePersistent(ctx, src.ID)
	if err != nil || n4 != 1 || len(observed) != 2 || observed[1] != "modified:downtime.csv" {
		t.Fatalf("expected modified event, n4=%d observed=%v err=%v", n4, observed, err)
	}
}

func TestWatcherOnFileErrorRetryAndScanNowBaseline(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(start)

	base := t.TempDir()
	watchDir := filepath.Join(base, "watch")
	_ = os.MkdirAll(watchDir, 0o750)

	oldFile := filepath.Join(watchDir, "old.csv")
	newFile := filepath.Join(watchDir, "fresh.csv")
	_ = os.WriteFile(oldFile, []byte("old"), 0o600)
	_ = os.WriteFile(newFile, []byte("fresh"), 0o600)
	_ = os.Chtimes(oldFile, start.Add(-2*time.Hour), start.Add(-2*time.Hour))
	_ = os.Chtimes(newFile, start.Add(-1*time.Minute), start.Add(-1*time.Minute))

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(base, "retry.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	src, err := st.CreateWatchSource(ctx, domain.WatchSource{
		Name:          "Retry Source",
		Path:          watchDir,
		IncludeGlobs:  []string{"*.csv"},
		Events:        []string{"created"},
		SettleSeconds: 1,
		Enabled:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	sb, _ := security.NewPathSandbox([]string{watchDir})

	failOnce := true
	dispatched := 0
	svc := NewService(ServiceOptions{
		Store:   st,
		Sandbox: sb,
		Clock:   clk,
		Backend: "polling",
		OnFile: func(_ context.Context, _ domain.WatchSource, _ domain.FileContext) ([]string, int, error) {
			dispatched++
			if failOnce {
				failOnce = false
				return nil, 0, errors.New("transient planner failure")
			}
			return []string{"rul_1"}, 1, nil
		},
	})

	// 1. Scan Now (ReconcileSource) before any prior reconcile baselines old.csv and tries fresh.csv.
	// Because onFile fails on fresh.csv, watch_file_states MUST NOT commit fresh.csv, while old.csv IS baselined.
	n, err := svc.ReconcileSource(ctx, src.ID, 10*time.Minute)
	if err != nil || n != 1 || dispatched != 1 {
		t.Fatalf("ReconcileSource failed: n=%d dispatched=%d err=%v", n, dispatched, err)
	}
	states, _ := st.ListWatchFileStates(ctx, src.ID)
	if _, hasOld := states["old.csv"]; !hasOld {
		t.Fatal("expected old.csv to be baselined by first Scan Now")
	}
	if _, hasFresh := states["fresh.csv"]; hasFresh {
		t.Fatal("expected fresh.csv NOT committed to watch_file_states after onFile error")
	}

	// 2. Subsequent persistent reconcile retries fresh.csv (succeeds!) and ignores baselined old.csv.
	n2, err := svc.ReconcileSourcePersistent(ctx, src.ID)
	if err != nil || n2 != 1 || dispatched != 2 {
		t.Fatalf("expected fresh.csv retried cleanly, n2=%d dispatched=%d err=%v", n2, dispatched, err)
	}
	states2, _ := st.ListWatchFileStates(ctx, src.ID)
	if _, hasFresh := states2["fresh.csv"]; !hasFresh {
		t.Fatal("expected fresh.csv committed to watch_file_states after successful onFile")
	}
}

func TestEmbeddedTzdataAndTimezoneDateExpansion(t *testing.T) {
	// Point ZONEINFO to a missing path to confirm embedded time/tzdata resolves IANA zones cleanly.
	t.Setenv("ZONEINFO", filepath.Join(t.TempDir(), "missing-zoneinfo"))

	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("time.LoadLocation(Asia/Shanghai) failed: %v", err)
	}
	// 2026-12-31 18:30 UTC is 2027-01-01 02:30 in Asia/Shanghai (crosses year/month/day boundary).
	ref := time.Date(2026, 12, 31, 18, 30, 0, 0, time.UTC)
	if local := ref.In(loc); local.Year() != 2027 || local.Month() != time.January || local.Day() != 1 {
		t.Fatalf("unexpected local time in Asia/Shanghai: %s", local)
	}

	got, err := ExpandDatePlaceholders("reports/{YYYY}/{MM}/{DD}/summary_{date:%Y%m%d}.csv", ref, "Asia/Shanghai")
	if err != nil {
		t.Fatalf("ExpandDatePlaceholders failed: %v", err)
	}
	want := "reports/2027/01/01/summary_20270101.csv"
	if got != want {
		t.Fatalf("ExpandDatePlaceholders = %q, want %q", got, want)
	}
}

func TestWindowsBackslashGlobsDateMatchingAndLegacyRegex(t *testing.T) {
	ctx := context.Background()
	// 2026-12-31 18:30 UTC -> 2027-01-01 02:30 Asia/Shanghai
	ref := time.Date(2026, 12, 31, 18, 30, 0, 0, time.UTC)

	ruleCases := []struct {
		name    string
		pattern string
		relPath string
		tz      string
		want    bool
	}{
		{
			name:    "windows backslash path with deep segment is glob not regex",
			pattern: `ops\nested\deep\*.csv`,
			relPath: "ops/nested/deep/metrics.csv",
			tz:      "UTC",
			want:    true,
		},
		{
			name:    "windows backslash path with daily weekly sales data segments",
			pattern: `daily\sales\weekly\data\*.xlsx`,
			relPath: "daily/sales/weekly/data/q4.xlsx",
			tz:      "UTC",
			want:    true,
		},
		{
			name:    "windows backslash non-ascii directory glob",
			pattern: "\u8d22\u52a1\u62a5\u8868\\2026\\12\\*.csv",
			relPath: "\u8d22\u52a1\u62a5\u8868/2026/12/ledger.csv",
			tz:      "UTC",
			want:    true,
		},
		{
			name:    "windows backslash with timezone date tokens",
			pattern: `exports\{YYYY}\{MM}\deep\report_{date:%Y%m%d}.csv`,
			relPath: "exports/2027/01/deep/report_20270101.csv",
			tz:      "Asia/Shanghai",
			want:    true,
		},
		{
			name:    "date tokens evaluated in UTC do not match next-day Shanghai path",
			pattern: "exports/{YYYY}/{MM}/report_{DD}.csv",
			relPath: "exports/2027/01/report_01.csv",
			tz:      "UTC",
			want:    false,
		},
		{
			name:    "legacy regex wildcard dot-star",
			pattern: `.*\.csv$`,
			relPath: "ops/nested/deep/metrics.csv",
			tz:      "UTC",
			want:    true,
		},
		{
			name:    "legacy anchored regex with digit quantifier",
			pattern: `^reports/\d{4}\.csv$`,
			relPath: "reports/2026.csv",
			tz:      "UTC",
			want:    true,
		},
		{
			name:    "legacy unanchored regex with digit escape",
			pattern: `inv_\d+\.pdf`,
			relPath: "billing/inv_202612.pdf",
			tz:      "UTC",
			want:    true,
		},
		{
			name:    "legacy single digit before dot escape",
			pattern: `part_\d\.csv`,
			relPath: "part_3.csv",
			tz:      "UTC",
			want:    true,
		},
		{
			name:    "explicit regex prefix with date token",
			pattern: `regex:^reports/{YYYY}/\d{2}/summary\.csv$`,
			relPath: "reports/2027/01/summary.csv",
			tz:      "Asia/Shanghai",
			want:    true,
		},
	}

	for _, tc := range ruleCases {
		got, err := MatchRulePatternAt(tc.pattern, tc.relPath, ref, tc.tz)
		if err != nil {
			t.Fatalf("%s: MatchRulePatternAt(%q, %q) returned unexpected error: %v", tc.name, tc.pattern, tc.relPath, err)
		}
		if got != tc.want {
			t.Fatalf("%s: MatchRulePatternAt(%q, %q) = %v, want %v", tc.name, tc.pattern, tc.relPath, got, tc.want)
		}
	}

	// Backward-compatible MatchRulePattern and MatchSourceFilters expand current UTC date placeholders.
	nowUTC := time.Now().UTC()
	todayRel := "exports/" + nowUTC.Format("2006/01") + "/daily.csv"
	if ok, err := MatchRulePattern("exports/{YYYY}/{MM}/*.csv", todayRel); err != nil || !ok {
		t.Fatalf("MatchRulePattern UTC expansion failed for %q: ok=%v err=%v", todayRel, ok, err)
	}
	if !MatchSourceFilters(todayRel, []string{`exports\{YYYY}\{MM}\*.csv`}, nil, true) {
		t.Fatalf("MatchSourceFilters UTC expansion failed for %q", todayRel)
	}

	// MatchSourceFiltersAt honors reference timestamp + timezone and Windows backslashes.
	if !MatchSourceFiltersAt(
		"ops/nested/deep/2027/01/sales.csv",
		[]string{`ops\nested\deep\{YYYY}\{MM}\*.csv`},
		[]string{`*\*.tmp`},
		true,
		ref,
		"Asia/Shanghai",
	) {
		t.Fatal("expected MatchSourceFiltersAt to match Windows backslash date glob in Asia/Shanghai")
	}

	// Watcher Service reconcile uses DefaultTimezone when evaluating WatchSource include_globs.
	base := t.TempDir()
	watchDir := filepath.Join(base, "watch")
	shanghaiDir := filepath.Join(watchDir, "2027", "01")
	_ = os.MkdirAll(shanghaiDir, 0o750)
	clk := domain.NewFakeClock(ref)

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(base, "tz.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	src, err := st.CreateWatchSource(ctx, domain.WatchSource{
		Name:          "Dated Reports",
		Path:          watchDir,
		Recursive:     true,
		IncludeGlobs:  []string{`{YYYY}\{MM}\*.csv`},
		Events:        []string{"created"},
		SettleSeconds: 1,
		Enabled:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Baseline empty directory first, then arrive a settled file in 2027/01 (Shanghai date).
	sb, err := security.NewPathSandbox([]string{watchDir})
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	svc := NewService(ServiceOptions{
		Store:           st,
		Sandbox:         sb,
		Clock:           clk,
		Backend:         "polling",
		DefaultTimezone: "Asia/Shanghai",
		OnFile: func(_ context.Context, _ domain.WatchSource, fc domain.FileContext) ([]string, int, error) {
			seen = append(seen, fc.RelativePath)
			return nil, 0, nil
		},
	})
	if _, err := svc.ReconcileSourcePersistent(ctx, src.ID); err != nil {
		t.Fatal(err)
	}

	reportFile := filepath.Join(shanghaiDir, "closing.csv")
	_ = os.WriteFile(reportFile, []byte("ok"), 0o600)
	_ = os.Chtimes(reportFile, ref.Add(2*time.Second), ref.Add(2*time.Second))
	clk.Advance(10 * time.Second)

	n, err := svc.ReconcileSourcePersistent(ctx, src.ID)
	if err != nil || n != 1 || len(seen) != 1 || seen[0] != "2027/01/closing.csv" {
		t.Fatalf("expected dated WatchSource glob to match in Asia/Shanghai, n=%d seen=%v err=%v", n, seen, err)
	}
}

func TestAttachmentMissingVsExpiredDistinction(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	base := t.TempDir()
	watchDir := filepath.Join(base, "watch")
	snapsDir := filepath.Join(base, "snaps")
	blobsDir := filepath.Join(base, "blobs")
	_ = os.MkdirAll(watchDir, 0o750)

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(base, "att.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	bs, err := blob.NewStore(blobsDir, snapsDir, st, 10<<20, clk)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := security.NewPathSandbox([]string{watchDir}, blobsDir)
	if err != nil {
		t.Fatal(err)
	}
	resolver := NewAttachmentResolver(sb, snapsDir, 1024*1024, clk)
	rules := []domain.AttachmentRule{{
		Pattern:       "report_*.csv",
		Required:      true,
		MaxAgeMinutes: 10,
	}}
	fileCtx := &domain.FileContext{Root: watchDir}

	// 1. Empty directory (0 files matched on disk) + required + max_age_minutes MUST return ERR_ATTACHMENT_MISSING.
	if _, err := resolver.Resolve("dlv_empty", rules, fileCtx, "UTC"); err == nil {
		t.Fatal("expected Resolve error on empty directory")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.ErrCodeAttachmentMissing {
		t.Fatalf("Resolve on empty dir: got %v, want %s", err, domain.ErrCodeAttachmentMissing)
	}

	if _, err := resolver.ResolveToBlobs(ctx, bs, rules, fileCtx, "UTC", 0); err == nil {
		t.Fatal("expected ResolveToBlobs error on empty directory")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.ErrCodeAttachmentMissing {
		t.Fatalf("ResolveToBlobs on empty dir: got %v, want %s", err, domain.ErrCodeAttachmentMissing)
	}

	// 2. Stale file exists on disk (older than max_age_minutes=10) -> MUST return ERR_ATTACHMENT_EXPIRED.
	staleFile := filepath.Join(watchDir, "report_20261210.csv")
	_ = os.WriteFile(staleFile, []byte("stale-content"), 0o600)
	staleTime := now.Add(-25 * time.Minute)
	_ = os.Chtimes(staleFile, staleTime, staleTime)

	if _, err := resolver.Resolve("dlv_stale", rules, fileCtx, "UTC"); err == nil {
		t.Fatal("expected Resolve error on stale file")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.ErrCodeAttachmentExpired {
		t.Fatalf("Resolve on stale file: got %v, want %s", err, domain.ErrCodeAttachmentExpired)
	}

	if _, err := resolver.ResolveToBlobs(ctx, bs, rules, fileCtx, "UTC", 0); err == nil {
		t.Fatal("expected ResolveToBlobs error on stale file")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.ErrCodeAttachmentExpired {
		t.Fatalf("ResolveToBlobs on stale file: got %v, want %s", err, domain.ErrCodeAttachmentExpired)
	}
}
