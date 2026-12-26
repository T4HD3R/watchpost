package blob_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T4HD3R/watchpost/internal/blob"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

func TestCASBlobPutDedupSandboxAndOpen(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	watchDir := filepath.Join(base, "watch")
	_ = os.MkdirAll(dataDir, 0o750)
	_ = os.MkdirAll(watchDir, 0o750)

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(dataDir, "test.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	bs, err := blob.NewStore(filepath.Join(dataDir, "blobs"), filepath.Join(dataDir, "snapshots"), st, 10<<20, clk)
	if err != nil {
		t.Fatal(err)
	}

	sb, err := security.NewPathSandbox([]string{watchDir}, dataDir)
	if err != nil {
		t.Fatal(err)
	}

	// PutFile streams and deduplicates identical content.
	src1 := filepath.Join(watchDir, "a.txt")
	src2 := filepath.Join(watchDir, "b.txt")
	_ = os.WriteFile(src1, []byte("hello-cas-vault"), 0o600)
	_ = os.WriteFile(src2, []byte("hello-cas-vault"), 0o600)

	m1, err := bs.PutFile(ctx, sb, src1)
	if err != nil {
		t.Fatalf("PutFile 1 failed: %v", err)
	}
	m2, err := bs.PutFile(ctx, sb, src2)
	if err != nil {
		t.Fatalf("PutFile 2 failed: %v", err)
	}
	if m1.SHA256 != m2.SHA256 || m1.Size != int64(len("hello-cas-vault")) {
		t.Fatalf("expected identical deduped blob: %+v vs %+v", m1, m2)
	}

	// PutFile rejects files inside denied DataDir.
	secretFile := filepath.Join(dataDir, ".master.key")
	_ = os.WriteFile(secretFile, []byte("secret"), 0o600)
	if _, err := bs.PutFile(ctx, sb, secretFile); err == nil {
		t.Fatal("expected PutFile to reject DataDir file via sandbox")
	}

	// PutReader enforces maxBytes.
	if _, err := bs.PutReader(ctx, strings.NewReader("0123456789"), 5); err == nil {
		t.Fatal("expected ERR_ATTACHMENT_TOO_LARGE")
	} else if appErr, ok := domain.AsAppError(err); !ok || appErr.Code != domain.ErrCodeAttachmentTooLarge {
		t.Fatalf("expected ERR_ATTACHMENT_TOO_LARGE, got %v", err)
	}

	// Open validates SHA-256 hex and streams exact bytes.
	if _, _, err := bs.Open("../etc/passwd"); err == nil {
		t.Fatal("expected invalid sha256 to be rejected")
	}
	f, sz, err := bs.Open(m1.SHA256)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer func() { _ = f.Close() }()
	got, _ := io.ReadAll(f)
	if sz != m1.Size || string(got) != "hello-cas-vault" {
		t.Fatalf("unexpected open content: size=%d data=%q", sz, string(got))
	}
}

func TestCASBlobDeclarativePinningAndGC(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	base := t.TempDir()
	blobsDir := filepath.Join(base, "blobs")
	legacySnaps := filepath.Join(base, "snapshots")
	_ = os.MkdirAll(filepath.Join(legacySnaps, "dlv_old"), 0o750)
	_ = os.WriteFile(filepath.Join(legacySnaps, "dlv_old", "legacy.bin"), []byte("old-snap"), 0o600)

	st, err := store.Open(ctx, store.Options{Path: filepath.Join(base, "gc.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	bs, err := blob.NewStore(blobsDir, legacySnaps, st, 200, clk)
	if err != nil {
		t.Fatal(err)
	}

	// Create 3 blobs of 100 bytes each (total 300 > 200 quota):
	// 1. pinnedBlob: linked to a pending delivery (MUST NOT be evicted)
	// 2. signedBlob: unpinned, has active signed download (evicted AFTER plain unpinned)
	// 3. unpinnedBlob: unpinned, no signed download (evicted FIRST)
	pinnedMeta, err := bs.PutReader(ctx, bytes.NewReader(bytes.Repeat([]byte("A"), 100)), 0)
	if err != nil {
		t.Fatal(err)
	}
	signedMeta, err := bs.PutReader(ctx, bytes.NewReader(bytes.Repeat([]byte("B"), 100)), 0)
	if err != nil {
		t.Fatal(err)
	}
	unpinnedMeta, err := bs.PutReader(ctx, bytes.NewReader(bytes.Repeat([]byte("C"), 100)), 0)
	if err != nil {
		t.Fatal(err)
	}

	// Pin pinnedMeta to a pending delivery.
	dlv, _, err := st.EnqueueDelivery(ctx, domain.Delivery{
		ChannelCategory: domain.CategoryEmail,
		ChannelDriver:   domain.DriverSMTP,
		ChannelName:     "SMTP",
		TriggerKind:     domain.TriggerManual,
		IdempotencyKey:  "gc-pin-1",
		Status:          domain.DeliveryPending,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.LinkDeliveryBlobs(ctx, dlv.ID, []domain.DeliveryBlob{{
		DeliveryID:    dlv.ID,
		SHA256:        pinnedMeta.SHA256,
		SourceName:    "a.bin",
		DeliveredName: "a.bin",
		Size:          100,
	}}); err != nil {
		t.Fatal(err)
	}

	// Add active signed download for signedMeta.
	if _, err := st.CreateSignedDownload(ctx, domain.SignedDownload{
		TokenHash:  security.HashToken("wpd_active_1"),
		BlobSHA256: signedMeta.SHA256,
		Filename:   "b.bin",
		Size:       100,
		ExpiresAt:  now.Add(7 * 24 * time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	// Create an old audit log (>30 days ago) and an orphan temp file (>15m ago) and an unindexed blob (>15m ago).
	_ = st.RecordAudit(ctx, "admin", "test.old", "rule", "rul_1", nil)
	oldTmp := filepath.Join(blobsDir, "tmp", "tmp_stale")
	_ = os.WriteFile(oldTmp, []byte("orphan"), 0o600)
	_ = os.Chtimes(oldTmp, now.Add(-30*time.Minute), now.Add(-30*time.Minute))

	orphanShard := filepath.Join(blobsDir, "ff")
	_ = os.MkdirAll(orphanShard, 0o750)
	orphanFile := filepath.Join(orphanShard, strings.Repeat("f", 64))
	_ = os.WriteFile(orphanFile, []byte("unindexed"), 0o600)
	_ = os.Chtimes(orphanFile, now.Add(-30*time.Minute), now.Add(-30*time.Minute))

	// Verify DiskUsage reports 3 blobs, 1 pinned.
	usage, err := bs.DiskUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if usage.BlobCount != 3 || usage.PinnedBlobCount != 1 || usage.TotalDiskBytes != 300 || usage.PinnedDiskBytes != 100 {
		t.Fatalf("unexpected DiskUsage: %+v", usage)
	}

	// Advance clock by 1 hour (within 30d retention, over 200B quota).
	clk.Advance(1 * time.Hour)
	rep, err := bs.RunGC(ctx, 30, 200)
	if err != nil {
		t.Fatalf("RunGC failed: %v", err)
	}
	if rep.EvictedBlobs != 1 || rep.ReclaimedBytes != 100 {
		t.Fatalf("expected 1 unpinned blob evicted to satisfy 200B quota, got: %+v", rep)
	}
	if rep.SweptTempFiles != 1 || rep.SweptOrphanFile != 1 || rep.SweptLegacySnap != 1 {
		t.Fatalf("expected temp, orphan, and legacy snapshot sweep, got: %+v", rep)
	}
	// unpinnedMeta must be gone; pinnedMeta and signedMeta must remain.
	if _, _, err := bs.Open(unpinnedMeta.SHA256); err == nil {
		t.Fatal("expected unpinnedMeta to be evicted first")
	}
	if f, _, err := bs.Open(pinnedMeta.SHA256); err != nil {
		t.Fatalf("pinnedMeta must survive GC: %v", err)
	} else {
		_ = f.Close()
	}
	if f, _, err := bs.Open(signedMeta.SHA256); err != nil {
		t.Fatalf("signedMeta with active signed_download must survive before unpinned: %v", err)
	} else {
		_ = f.Close()
	}

	// Advance 35 days: audit_logs and expired signed_downloads + signedMeta should be pruned, pinnedMeta STILL protected!
	clk.Advance(35 * 24 * time.Hour)
	rep2, err := bs.RunGC(ctx, 30, 200)
	if err != nil {
		t.Fatalf("RunGC #2 failed: %v", err)
	}
	if rep2.PrunedDBRows < 2 {
		t.Fatalf("expected audit_logs and expired signed_downloads pruned, got %+v", rep2)
	}
	if _, _, err := bs.Open(signedMeta.SHA256); err == nil {
		t.Fatal("expected expired signedMeta to be evicted after 35 days")
	}
	if f, _, err := bs.Open(pinnedMeta.SHA256); err != nil {
		t.Fatalf("pinnedMeta MUST STILL survive retention GC while delivery is pending: %v", err)
	} else {
		_ = f.Close()
	}
}

func TestCASBlobGraceWindowsProtectInFlightUploads(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	clk := domain.NewFakeClock(now)

	base := t.TempDir()
	blobsDir := filepath.Join(base, "blobs")
	st, err := store.Open(ctx, store.Options{Path: filepath.Join(base, "r02.sqlite3"), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	// Very small quota (50 bytes) so a 100-byte fresh blob immediately exceeds quota.
	bs, err := blob.NewStore(blobsDir, "", st, 50, clk)
	if err != nil {
		t.Fatal(err)
	}

	freshMeta, err := bs.PutReader(ctx, bytes.NewReader(bytes.Repeat([]byte("Z"), 100)), 0)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate an in-flight unindexed file renamed onto disk 2 minutes ago (<15m grace).
	shard := filepath.Join(blobsDir, "ee")
	_ = os.MkdirAll(shard, 0o750)
	freshOrphan := filepath.Join(shard, strings.Repeat("e", 64))
	_ = os.WriteFile(freshOrphan, []byte("in-flight"), 0o600)
	_ = os.Chtimes(freshOrphan, now.Add(-2*time.Minute), now.Add(-2*time.Minute))

	// RunGC immediately (within 5m quota grace and 15m unindexed grace): NEITHER may be removed!
	rep, err := bs.RunGC(ctx, 30, 50)
	if err != nil {
		t.Fatalf("RunGC failed: %v", err)
	}
	if rep.EvictedBlobs != 0 || rep.SweptOrphanFile != 0 {
		t.Fatalf("GC grace windows violated: expected 0 evictions/sweeps, got %+v", rep)
	}
	if f, _, err := bs.Open(freshMeta.SHA256); err != nil {
		t.Fatalf("fresh blob within 5m grace should survive: %v", err)
	} else {
		_ = f.Close()
	}
	if _, err := os.Stat(freshOrphan); err != nil {
		t.Fatalf("fresh unindexed file within 15m grace should survive: %v", err)
	}

	// Advance 20 minutes (past both 5m and 15m grace windows): BOTH should now be reclaimed!
	clk.Advance(20 * time.Minute)
	rep2, err := bs.RunGC(ctx, 30, 50)
	if err != nil {
		t.Fatalf("RunGC #2 failed: %v", err)
	}
	if rep2.EvictedBlobs != 1 || rep2.SweptOrphanFile != 1 {
		t.Fatalf("expected both reclaimed after grace windows elapsed, got %+v", rep2)
	}
}

func TestUploadStageRecovery(t *testing.T) {
	ctx := context.Background()
	clk := domain.NewFakeClock(time.Now().UTC())
	dir := t.TempDir()
	db, e := store.Open(ctx, store.Options{Path: filepath.Join(dir, "test.sqlite3"), Clock: clk})
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = db.Close() }()
	bs, e := blob.NewStore(filepath.Join(dir, "blobs"), filepath.Join(dir, "snapshots"), db, 1<<20, clk)
	if e != nil {
		t.Fatal(e)
	}
	staged := filepath.Join(dir, "blobs", "tmp", "uploads")
	if e = os.MkdirAll(staged, 0700); e != nil {
		t.Fatal(e)
	}
	active, orphan, recent := domain.NewID("upl"), domain.NewID("upl"), domain.NewID("upl")
	for _, id := range []string{active, orphan, recent} {
		p := filepath.Join(staged, id)
		if e = os.WriteFile(p, []byte("fixture"), 0600); e != nil {
			t.Fatal(e)
		}
		if id != recent {
			old := clk.Now().Add(-25 * time.Hour)
			if e = os.Chtimes(p, old, old); e != nil {
				t.Fatal(e)
			}
		}
	}
	if e = db.ReserveUpload(ctx, store.UploadSession{ID: active, Owner: "fixture", Name: "active", Size: 7, Expiry: clk.Now().Add(time.Hour)}, 1024); e != nil {
		t.Fatal(e)
	}
	if _, e = bs.RunGC(ctx, 1, 1<<20); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(staged, orphan)); !os.IsNotExist(e) {
		t.Fatal("unindexed stale file was not swept")
	}
	for _, id := range []string{active, recent} {
		if _, e = os.Stat(filepath.Join(staged, id)); e != nil {
			t.Fatal(e)
		}
	}
}
