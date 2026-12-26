package blob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
	"github.com/T4HD3R/watchpost/internal/store"
)

const (
	copyBufferSize = 64 * 1024 // 64 KiB O(1) streaming buffer
	tmpOrphanAge   = 15 * time.Minute
)

// Meta describes a stored content-addressed blob.
type Meta struct {
	SHA256  string
	Size    int64
	RelPath string
	AbsPath string
}

// GCReport summarizes what a RunGC pass reclaimed.
type GCReport struct {
	PrunedDBRows    int64 `json:"pruned_db_rows"`
	EvictedBlobs    int   `json:"evicted_blobs"`
	ReclaimedBytes  int64 `json:"reclaimed_bytes"`
	SweptTempFiles  int   `json:"swept_temp_files"`
	SweptOrphanFile int   `json:"swept_orphan_files"`
	SweptLegacySnap int   `json:"swept_legacy_snapshots"`
}

// Store manages Watchpost's Content-Addressable Storage (CAS) Blob Vault under <DataDir>/blobs/
// with streaming O(1)-memory ingestion and declarative pin-based garbage collection.
type Store struct {
	blobsDir         string
	legacySnapDir    string
	db               *store.Store
	clock            domain.Clock
	maxBlobDiskBytes int64
}

// NewStore creates a CAS blob store rooted at blobsDir (e.g. cfg.BlobsDir()).
func NewStore(blobsDir, legacySnapshotsDir string, db *store.Store, maxBlobDiskBytes int64, clock domain.Clock) (*Store, error) {
	if strings.TrimSpace(blobsDir) == "" {
		return nil, fmt.Errorf("blobsDir must not be empty")
	}
	if clock == nil {
		clock = domain.SystemClock{}
	}
	if maxBlobDiskBytes <= 0 {
		maxBlobDiskBytes = 10 << 30 // 10 GiB
	}
	if err := os.MkdirAll(filepath.Join(blobsDir, "tmp"), 0o750); err != nil {
		return nil, fmt.Errorf("create blobs tmp dir: %w", err)
	}
	return &Store{
		blobsDir:         blobsDir,
		legacySnapDir:    legacySnapshotsDir,
		db:               db,
		clock:            clock,
		maxBlobDiskBytes: maxBlobDiskBytes,
	}, nil
}

// PutFile streams a local file into the CAS vault with O(1) RAM.
// When sandbox is non-nil, srcPath is re-resolved through sandbox.Resolve immediately before os.Open
// to defeat symlink TOCTOU races.
func (s *Store) PutFile(ctx context.Context, sandbox *security.PathSandbox, srcPath string) (Meta, error) {
	resolved := srcPath
	if sandbox != nil {
		var err error
		resolved, err = sandbox.Resolve(srcPath)
		if err != nil {
			return Meta{}, err
		}
	}
	f, err := os.Open(resolved) //nolint:gosec // validated by PathSandbox.Resolve above
	if err != nil {
		if os.IsNotExist(err) {
			return Meta{}, domain.PermanentDeliveryError(
				domain.ErrCodeAttachmentMissing,
				"attachment source file could not be opened",
				err,
				map[string]any{"path": srcPath},
			)
		}
		return Meta{}, fmt.Errorf("open source file: %w", err)
	}
	defer func() { _ = f.Close() }()
	return s.PutReader(ctx, f, 0)
}

// PutReader streams r into a temp file, hashes it with SHA-256, enforces maxBytes (when > 0),
// atomically moves it into <blobsDir>/<sha[:2]>/<sha>, and upserts cas_blobs.
func (s *Store) PutReader(ctx context.Context, r io.Reader, maxBytes int64) (Meta, error) {
	if err := ctx.Err(); err != nil {
		return Meta{}, err
	}
	tmpDir := filepath.Join(s.blobsDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o750); err != nil {
		return Meta{}, fmt.Errorf("ensure blobs tmp dir: %w", err)
	}
	tmpPath := filepath.Join(tmpDir, "tmp_"+domain.NewID("blb"))
	tmpFile, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // controlled tmp path
	if err != nil {
		return Meta{}, fmt.Errorf("create blob temp file: %w", err)
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	mw := io.MultiWriter(tmpFile, hasher)

	reader := r
	if maxBytes > 0 {
		reader = io.LimitReader(r, maxBytes+1)
	}
	buf := make([]byte, copyBufferSize)
	written, copyErr := copyWithContext(ctx, mw, reader, buf)
	closeErr := tmpFile.Close()
	if copyErr != nil {
		return Meta{}, fmt.Errorf("stream blob content: %w", copyErr)
	}
	if closeErr != nil {
		return Meta{}, fmt.Errorf("close blob temp file: %w", closeErr)
	}
	if maxBytes > 0 && written > maxBytes {
		return Meta{}, domain.PermanentDeliveryError(
			domain.ErrCodeAttachmentTooLarge,
			fmt.Sprintf("artifact exceeds maximum allowed size of %s", domain.FormatBytes(maxBytes)),
			nil,
			map[string]any{"max_bytes": maxBytes},
		)
	}

	shaHex := hex.EncodeToString(hasher.Sum(nil))
	relPath := filepath.Join(shaHex[:2], shaHex)
	finalPath := filepath.Join(s.blobsDir, relPath)
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o750); err != nil {
		return Meta{}, fmt.Errorf("create blob shard dir: %w", err)
	}

	// Instant deduplication: if destination blob already exists on disk, discard temp file.
	if _, statErr := os.Stat(finalPath); statErr == nil {
		_ = os.Remove(tmpPath)
		cleanupTmp = false
	} else {
		if err := os.Rename(tmpPath, finalPath); err != nil {
			// Handle concurrent writer race where another goroutine moved the identical hash first.
			if _, raceErr := os.Stat(finalPath); raceErr == nil {
				_ = os.Remove(tmpPath)
				cleanupTmp = false
			} else {
				return Meta{}, fmt.Errorf("commit blob file: %w", err)
			}
		} else {
			cleanupTmp = false
		}
	}

	now := s.clock.Now()
	if s.db != nil {
		if err := s.db.UpsertCASBlob(ctx, domain.CASBlob{
			SHA256:       shaHex,
			Size:         written,
			RelPath:      filepath.ToSlash(relPath),
			CreatedAt:    now,
			LastAccessed: now,
		}); err != nil {
			return Meta{}, fmt.Errorf("upsert cas_blob: %w", err)
		}
	}

	return Meta{
		SHA256:  shaHex,
		Size:    written,
		RelPath: filepath.ToSlash(relPath),
		AbsPath: finalPath,
	}, nil
}

// Path returns the validated on-disk path for a 64-char lowercase hex SHA-256 hash.
func (s *Store) Path(sha256Hex string) (string, error) {
	if !isValidSHA256Hex(sha256Hex) {
		return "", domain.ValidationError("invalid blob sha256", map[string]any{"sha256": sha256Hex})
	}
	return filepath.Join(s.blobsDir, sha256Hex[:2], sha256Hex), nil
}

// Open validates the SHA-256 hash and opens the immutable blob file read-only along with its exact byte size.
func (s *Store) Open(sha256Hex string) (*os.File, int64, error) {
	p, err := s.Path(sha256Hex)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(p) //nolint:gosec // validated 64-char hex shard path under blobsDir
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, domain.NotFoundError("blob", sha256Hex)
		}
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

// DiskUsage reports current CAS blob counts, pinned counts, disk bytes, and configured quota.
func (s *Store) DiskUsage(ctx context.Context) (domain.StorageStats, error) {
	if s.db == nil {
		return domain.StorageStats{MaxBlobDiskBytes: s.maxBlobDiskBytes}, nil
	}
	return s.db.GetStorageStats(ctx, s.maxBlobDiskBytes)
}

// RunGC executes the 4-stage declarative deterministic garbage collector:
//  1. Prune expired rows in deliveries, file_events, user_sessions, signed_downloads, and audit_logs.
//  2. Evict unpinned cas_blobs older than retentionDays without unexpired signed_downloads.
//  3. Enforce maxDiskBytes cap by evicting unpinned blobs (without active signed_downloads first, then oldest last_accessed).
//  4. Sweep orphan files in blobs/tmp/ (>15m), unindexed files under blobs/, and legacy snapshots/.
func (s *Store) RunGC(ctx context.Context, retentionDays int, maxDiskBytes int64) (GCReport, error) {
	var rep GCReport
	if maxDiskBytes <= 0 {
		maxDiskBytes = s.maxBlobDiskBytes
	}

	if s.db != nil {
		// Step 1: Prune expired database records (deliveries, file_events, user_sessions, signed_downloads, audit_logs).
		pruned, err := s.db.PruneOldRecords(ctx, retentionDays)
		if err != nil {
			return rep, fmt.Errorf("gc prune db records: %w", err)
		}
		rep.PrunedDBRows = pruned
		ids, e := s.db.PruneUploadSessions(ctx)
		if e != nil {
			return rep, e
		}
		for _, id := range ids {
			if filepath.Base(id) != id || !strings.HasPrefix(id, "upl_") {
				continue
			}
			if e = os.Remove(filepath.Join(s.blobsDir, "tmp", "uploads", id)); e == nil {
				rep.SweptTempFiles++
			} else if !errors.Is(e, os.ErrNotExist) {
				return rep, e
			}
		}

		if e = s.sweepUploadStages(ctx, &rep); e != nil {
			return rep, e
		}

		// Step 2: Evict unpinned expired blobs older than retentionDays without active signed_downloads.
		if retentionDays > 0 {
			cutoff := s.clock.Now().Add(-time.Duration(retentionDays) * 24 * time.Hour)
			expired, err := s.db.ListEvictableExpiredBlobs(ctx, cutoff)
			if err != nil {
				return rep, fmt.Errorf("gc list expired blobs: %w", err)
			}
			for _, b := range expired {
				if evErr := s.deleteBlob(ctx, b.SHA256); evErr == nil {
					rep.EvictedBlobs++
					rep.ReclaimedBytes += b.Size
				}
			}
		}

		// Step 3: Enforce maxDiskBytes quota across remaining unpinned blobs.
		if maxDiskBytes > 0 {
			stats, err := s.db.GetStorageStats(ctx, maxDiskBytes)
			if err != nil {
				return rep, fmt.Errorf("gc storage stats: %w", err)
			}
			if stats.TotalDiskBytes > maxDiskBytes {
				candidates, err := s.db.ListEvictableBlobsForQuota(ctx)
				if err != nil {
					return rep, fmt.Errorf("gc list quota candidates: %w", err)
				}
				curBytes := stats.TotalDiskBytes
				for _, b := range candidates {
					if curBytes <= maxDiskBytes {
						break
					}
					if evErr := s.deleteBlob(ctx, b.SHA256); evErr == nil {
						curBytes -= b.Size
						rep.EvictedBlobs++
						rep.ReclaimedBytes += b.Size
					}
				}
			}
		}
	}

	// Step 4a: Sweep orphan files in blobs/tmp/ older than 15 minutes.
	rep.SweptTempFiles += s.sweepTmpDir()

	// Step 4b: Sweep unindexed physical files under blobs/<shard>/.
	if s.db != nil {
		if known, err := s.db.ListAllCASBlobHashes(ctx); err == nil {
			rep.SweptOrphanFile = s.sweepUnindexedBlobs(known)
		}
	}

	// Step 4c: Sweep legacy <DataDir>/snapshots/ files.
	if s.legacySnapDir != "" {
		rep.SweptLegacySnap = s.sweepLegacySnapshots()
	}

	return rep, nil
}

func (s *Store) deleteBlob(ctx context.Context, sha256Hex string) error {
	p, err := s.Path(sha256Hex)
	if err == nil {
		if rmErr := os.Remove(p); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return rmErr
		}
	}
	if s.db != nil {
		return s.db.DeleteCASBlob(ctx, sha256Hex)
	}
	return nil
}

func (s *Store) sweepTmpDir() int {
	tmpDir := filepath.Join(s.blobsDir, "tmp")
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return 0
	}
	cutoff := s.clock.Now().Add(-tmpOrphanAge)
	swept := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			if os.Remove(filepath.Join(tmpDir, entry.Name())) == nil {
				swept++
			}
		}
	}
	return swept
}

func (s *Store) sweepUnindexedBlobs(known map[string]struct{}) int {
	entries, err := os.ReadDir(s.blobsDir)
	if err != nil {
		return 0
	}
	// Apply 15-minute ModTime grace period so concurrent PutReader commits (rename before DB upsert) are never swept.
	cutoff := s.clock.Now().Add(-tmpOrphanAge)
	swept := 0
	for _, shard := range entries {
		if !shard.IsDir() || shard.Name() == "tmp" {
			continue
		}
		shardPath := filepath.Join(s.blobsDir, shard.Name())
		files, err := os.ReadDir(shardPath)
		if err != nil {
			continue
		}
		for _, f := range files {
			if f.IsDir() {
				continue
			}
			if _, ok := known[f.Name()]; ok {
				continue
			}
			info, infoErr := f.Info()
			if infoErr != nil || !info.ModTime().Before(cutoff) {
				continue
			}
			if os.Remove(filepath.Join(shardPath, f.Name())) == nil {
				swept++
			}
		}
	}
	return swept
}

func (s *Store) sweepLegacySnapshots() int {
	root, err := os.OpenRoot(s.legacySnapDir)
	if err != nil {
		return 0
	}
	defer func() { _ = root.Close() }()

	swept := 0
	var dirs []string
	_ = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil //nolint:nilerr // best-effort legacy cleanup
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		if root.Remove(p) == nil {
			swept++
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = root.Remove(dirs[i])
	}
	return swept
}

func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader, buf []byte) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		nr, rErr := src.Read(buf)
		if nr > 0 {
			nw, wErr := dst.Write(buf[:nr])
			total += int64(nw)
			if wErr != nil {
				return total, wErr
			}
			if nr != nw {
				return total, io.ErrShortWrite
			}
		}
		if rErr != nil {
			if errors.Is(rErr, io.EOF) {
				return total, nil
			}
			return total, rErr
		}
	}
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
