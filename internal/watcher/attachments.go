package watcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/T4HD3R/watchpost/internal/blob"
	"github.com/T4HD3R/watchpost/internal/domain"
	"github.com/T4HD3R/watchpost/internal/security"
)

// AttachmentResolver resolves rule attachment patterns inside the configured PathSandbox,
// enforces freshness and size limits, applies rename mapping, and copies pre-send snapshots.
type AttachmentResolver struct {
	sandbox      *security.PathSandbox
	snapshotsDir string
	maxBytes     int64
	clock        domain.Clock
}

func NewAttachmentResolver(sandbox *security.PathSandbox, snapshotsDir string, maxBytes int64, clock domain.Clock) *AttachmentResolver {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	return &AttachmentResolver{
		sandbox:      sandbox,
		snapshotsDir: snapshotsDir,
		maxBytes:     maxBytes,
		clock:        clock,
	}
}

type ResolveOutput struct {
	Records  []domain.AttachmentRecord
	Warnings []string
}

// Resolve evaluates all AttachmentRules for one delivery and materializes pre-send snapshots.
func (r *AttachmentResolver) Resolve(
	deliveryID string,
	rules []domain.AttachmentRule,
	fileCtx *domain.FileContext,
	tz string,
) (ResolveOutput, error) {
	var out ResolveOutput
	if len(rules) == 0 {
		return out, nil
	}

	now := r.clock.Now()
	var totalBytes int64
	seenPaths := make(map[string]struct{})

	for _, rule := range rules {
		pattern, err := expandAttachmentPattern(rule.Pattern, fileCtx, now, tz)
		if err != nil {
			return out, err
		}

		matched, err := r.findMatches(pattern, fileCtx)
		if err != nil {
			return out, err
		}

		// Filter by freshness if max_age_minutes is set.
		expiredCount := 0
		if rule.MaxAgeMinutes > 0 && len(matched) > 0 {
			cutoff := now.Add(-time.Duration(rule.MaxAgeMinutes) * time.Minute)
			fresh := make([]matchedFile, 0, len(matched))
			for _, mf := range matched {
				if !mf.modTime.Before(cutoff) {
					fresh = append(fresh, mf)
				} else {
					expiredCount++
				}
			}
			if expiredCount > 0 {
				out.Warnings = append(out.Warnings, fmt.Sprintf("skipped %d stale file(s) older than %d minutes for pattern %q",
					expiredCount, rule.MaxAgeMinutes, rule.Pattern))
			}
			matched = fresh
		}

		if len(matched) == 0 {
			if rule.Required {
				code := domain.ErrCodeAttachmentMissing
				msg := fmt.Sprintf("required attachment pattern %q matched no files", rule.Pattern)
				if expiredCount > 0 {
					code = domain.ErrCodeAttachmentExpired
					msg = fmt.Sprintf("required attachment pattern %q matched no fresh files within %d minutes", rule.Pattern, rule.MaxAgeMinutes)
				}
				return out, domain.PermanentDeliveryError(code, msg, nil, map[string]any{"pattern": rule.Pattern})
			}
			continue
		}

		// Deterministic sort: newest mtime first, then filename descending (so 20261123 > 20261122 on mtime ties).
		sort.Slice(matched, func(i, j int) bool {
			if !matched[i].modTime.Equal(matched[j].modTime) {
				return matched[i].modTime.After(matched[j].modTime)
			}
			return matched[i].name > matched[j].name
		})
		if rule.LatestOnly {
			matched = matched[:1]
		}

		for _, mf := range matched {
			if _, dup := seenPaths[mf.path]; dup {
				continue
			}
			seenPaths[mf.path] = struct{}{}

			if totalBytes+mf.size > r.maxBytes {
				return out, domain.PermanentDeliveryError(
					domain.ErrCodeAttachmentTooLarge,
					fmt.Sprintf("attachments exceed maximum allowed size of %s", domain.FormatBytes(r.maxBytes)),
					nil,
					map[string]any{"max_bytes": r.maxBytes, "file": mf.name},
				)
			}
			totalBytes += mf.size

			deliveredName, renameErr := RenameFilename(mf.name, rule.RenamePattern, rule.RenameReplace, now, tz)
			if renameErr != nil {
				return out, renameErr
			}

			snapPath, hashHex, snapErr := r.copySnapshot(deliveryID, mf.path, deliveredName)
			if snapErr != nil {
				return out, snapErr
			}

			ct := mime.TypeByExtension(filepath.Ext(deliveredName))
			if ct == "" {
				ct = "application/octet-stream"
			}
			out.Records = append(out.Records, domain.AttachmentRecord{
				SourcePath:    mf.path,
				SourceName:    mf.name,
				DeliveredName: deliveredName,
				SnapshotPath:  snapPath,
				Size:          mf.size,
				SHA256:        hashHex,
				ContentType:   ct,
			})
		}
	}

	return out, nil
}

// ResolveToBlobs evaluates all AttachmentRules and streams matched files into the CAS Blob Vault
// at enqueue time with O(1) RAM. When maxTotalBytes > 0, total matched bytes are capped at maxTotalBytes;
// pass 0 to allow arbitrarily large blobs (bounded by blob store quota).
func (r *AttachmentResolver) ResolveToBlobs(
	ctx context.Context,
	blobStore *blob.Store,
	rules []domain.AttachmentRule,
	fileCtx *domain.FileContext,
	tz string,
	maxTotalBytes int64,
) (ResolveOutput, error) {
	var out ResolveOutput
	if len(rules) == 0 {
		return out, nil
	}

	now := r.clock.Now()
	var totalBytes int64
	seenPaths := make(map[string]struct{})

	for _, rule := range rules {
		pattern, err := expandAttachmentPattern(rule.Pattern, fileCtx, now, tz)
		if err != nil {
			return out, err
		}

		matched, err := r.findMatches(pattern, fileCtx)
		if err != nil {
			return out, err
		}

		expiredCount := 0
		if rule.MaxAgeMinutes > 0 && len(matched) > 0 {
			cutoff := now.Add(-time.Duration(rule.MaxAgeMinutes) * time.Minute)
			fresh := make([]matchedFile, 0, len(matched))
			for _, mf := range matched {
				if !mf.modTime.Before(cutoff) {
					fresh = append(fresh, mf)
				} else {
					expiredCount++
				}
			}
			if expiredCount > 0 {
				out.Warnings = append(out.Warnings, fmt.Sprintf("skipped %d stale file(s) older than %d minutes for pattern %q",
					expiredCount, rule.MaxAgeMinutes, rule.Pattern))
			}
			matched = fresh
		}

		if len(matched) == 0 {
			if rule.Required {
				code := domain.ErrCodeAttachmentMissing
				msg := fmt.Sprintf("required attachment pattern %q matched no files", rule.Pattern)
				if expiredCount > 0 {
					code = domain.ErrCodeAttachmentExpired
					msg = fmt.Sprintf("required attachment pattern %q matched no fresh files within %d minutes", rule.Pattern, rule.MaxAgeMinutes)
				}
				return out, domain.PermanentDeliveryError(code, msg, nil, map[string]any{"pattern": rule.Pattern})
			}
			continue
		}

		sort.Slice(matched, func(i, j int) bool {
			if !matched[i].modTime.Equal(matched[j].modTime) {
				return matched[i].modTime.After(matched[j].modTime)
			}
			return matched[i].name > matched[j].name
		})
		if rule.LatestOnly {
			matched = matched[:1]
		}

		for _, mf := range matched {
			if _, dup := seenPaths[mf.path]; dup {
				continue
			}
			seenPaths[mf.path] = struct{}{}

			if maxTotalBytes > 0 && totalBytes+mf.size > maxTotalBytes {
				return out, domain.PermanentDeliveryError(
					domain.ErrCodeAttachmentTooLarge,
					fmt.Sprintf("attachments exceed maximum allowed size of %s", domain.FormatBytes(maxTotalBytes)),
					nil,
					map[string]any{"max_bytes": maxTotalBytes, "file": mf.name},
				)
			}
			totalBytes += mf.size

			deliveredName, renameErr := RenameFilename(mf.name, rule.RenamePattern, rule.RenameReplace, now, tz)
			if renameErr != nil {
				return out, renameErr
			}

			meta, putErr := blobStore.PutFile(ctx, r.sandbox, mf.path)
			if putErr != nil {
				return out, putErr
			}

			ct := mime.TypeByExtension(filepath.Ext(deliveredName))
			if ct == "" {
				ct = "application/octet-stream"
			}
			out.Records = append(out.Records, domain.AttachmentRecord{
				SourcePath:    mf.path,
				SourceName:    mf.name,
				DeliveredName: deliveredName,
				SnapshotPath:  meta.AbsPath,
				BlobSHA256:    meta.SHA256,
				Size:          meta.Size,
				SHA256:        meta.SHA256,
				ContentType:   ct,
			})
		}
	}

	return out, nil
}

type matchedFile struct {
	path    string
	name    string
	size    int64
	modTime time.Time
}

func expandAttachmentPattern(pattern string, fileCtx *domain.FileContext, ref time.Time, tz string) (string, error) {
	expanded, err := ExpandDatePlaceholders(strings.TrimSpace(pattern), ref, tz)
	if err != nil {
		return "", err
	}
	if strings.Contains(expanded, "{file}") || strings.Contains(expanded, "{stem}") || strings.Contains(expanded, "{name}") {
		if fileCtx == nil || fileCtx.Path == "" {
			return "", domain.PermanentDeliveryError(
				domain.ErrCodeAttachmentMissing,
				fmt.Sprintf("attachment pattern %q requires a triggering file context", pattern),
				nil,
				map[string]any{"pattern": pattern},
			)
		}
		replacer := strings.NewReplacer(
			"{file}", fileCtx.Path,
			"{name}", fileCtx.Name,
			"{stem}", fileCtx.Stem,
		)
		expanded = replacer.Replace(expanded)
	}
	return expanded, nil
}

func (r *AttachmentResolver) findMatches(pattern string, fileCtx *domain.FileContext) ([]matchedFile, error) {
	target := filepath.FromSlash(strings.ReplaceAll(pattern, "\\", "/"))
	if !filepath.IsAbs(target) {
		switch {
		case fileCtx != nil && fileCtx.Root != "":
			target = filepath.Join(fileCtx.Root, target)
		case fileCtx != nil && fileCtx.Path != "":
			target = filepath.Join(filepath.Dir(fileCtx.Path), target)
		case len(r.sandbox.Roots()) > 0:
			target = filepath.Join(r.sandbox.Roots()[0], target)
		}
	}

	// If pattern contains "**", walk the longest non-glob prefix directory inside PathSandbox
	// and match with matchGlob (filepath.Glob cannot expand recursive "**").
	if strings.Contains(target, "**") {
		return r.findRecursiveGlobMatches(target)
	}

	// If pattern contains glob metacharacters, validate base directory first then filter every matched file through sandbox.
	if strings.ContainsAny(target, "*?[") {
		matches, err := filepath.Glob(target)
		if err != nil {
			return nil, domain.ValidationError("invalid attachment glob pattern", map[string]any{"pattern": pattern}).WithCause(err)
		}
		out := make([]matchedFile, 0, len(matches))
		for _, m := range matches {
			safe, sbErr := r.sandbox.Resolve(m)
			if sbErr != nil {
				return nil, sbErr
			}
			info, statErr := os.Stat(safe)
			if statErr != nil || info.IsDir() {
				continue
			}
			out = append(out, matchedFile{
				path:    safe,
				name:    info.Name(),
				size:    info.Size(),
				modTime: info.ModTime().UTC(),
			})
		}
		return out, nil
	}

	safe, err := r.sandbox.Resolve(target)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(safe)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if info.IsDir() {
		return nil, nil
	}
	return []matchedFile{{
		path:    safe,
		name:    info.Name(),
		size:    info.Size(),
		modTime: info.ModTime().UTC(),
	}}, nil
}

func (r *AttachmentResolver) findRecursiveGlobMatches(target string) ([]matchedFile, error) {
	slashTarget := filepath.ToSlash(filepath.Clean(target))
	segments := strings.Split(slashTarget, "/")
	splitIdx := len(segments)
	for i, seg := range segments {
		if strings.ContainsAny(seg, "*?[") {
			splitIdx = i
			break
		}
	}
	baseDir := filepath.FromSlash(strings.Join(segments[:splitIdx], "/"))
	if baseDir == "" {
		baseDir = string(filepath.Separator)
	}
	globSuffix := strings.Join(segments[splitIdx:], "/")

	safeBase, err := r.sandbox.Resolve(baseDir)
	if err != nil {
		return nil, err
	}
	info, statErr := os.Stat(safeBase)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return nil, nil
		}
		return nil, statErr
	}
	if !info.IsDir() {
		return nil, nil
	}

	var out []matchedFile
	walkErr := filepath.WalkDir(safeBase, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // skip unreadable subdirectories
		}
		if d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(safeBase, p)
		if relErr != nil {
			return nil //nolint:nilerr // skip entries outside base
		}
		normRel := filepath.ToSlash(rel)
		if !matchGlob(globSuffix, normRel, path.Base(normRel)) {
			return nil
		}
		safeFile, sbErr := r.sandbox.Resolve(p)
		if sbErr != nil {
			return nil //nolint:nilerr // skip symlink escaping sandbox
		}
		fInfo, fErr := os.Stat(safeFile)
		if fErr != nil || fInfo.IsDir() {
			return nil //nolint:nilerr // skip vanished or directory entries
		}
		out = append(out, matchedFile{
			path:    safeFile,
			name:    fInfo.Name(),
			size:    fInfo.Size(),
			modTime: fInfo.ModTime().UTC(),
		})
		return nil
	})
	return out, walkErr
}

func (r *AttachmentResolver) copySnapshot(deliveryID, srcPath, deliveredName string) (string, string, error) {
	if r.snapshotsDir == "" {
		hashHex, err := HashFileSHA256(srcPath)
		return srcPath, hashHex, err
	}
	dir := filepath.Join(r.snapshotsDir, deliveryID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", "", fmt.Errorf("create snapshot dir: %w", err)
	}
	dstPath := filepath.Join(dir, fmt.Sprintf("%s_%s", domain.NewID("att"), filepath.Base(deliveredName)))

	src, err := os.Open(srcPath)
	if err != nil {
		return "", "", domain.PermanentDeliveryError(domain.ErrCodeAttachmentMissing,
			"attachment source file could not be opened", err, map[string]any{"path": srcPath})
	}
	defer func() { _ = src.Close() }()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", "", fmt.Errorf("create snapshot file: %w", err)
	}
	defer func() { _ = dst.Close() }()

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(dst, h), src); err != nil {
		return "", "", fmt.Errorf("copy attachment snapshot: %w", err)
	}
	return dstPath, hex.EncodeToString(h.Sum(nil)), nil
}

// HashFileSHA256 computes the hex-encoded SHA-256 digest of a file.
func HashFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
