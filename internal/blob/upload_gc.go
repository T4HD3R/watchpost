package blob

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Crash between stage-file creation and SQLite reservation can leave an unindexed
// file. A full grace period plus an indexed existence check protects active uploads.
func (s *Store) sweepUploadStages(ctx context.Context, rep *GCReport) error {
	dir := filepath.Join(s.blobsDir, "tmp", "uploads")
	root, e := os.OpenRoot(dir)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	defer func() { _ = root.Close() }()
	d, e := root.Open(".")
	if e != nil {
		return e
	}
	defer func() { _ = d.Close() }()
	before := s.clock.Now().Add(-24 * time.Hour)
	for {
		entries, err := d.ReadDir(128)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		for _, v := range entries {
			if e = ctx.Err(); e != nil {
				return e
			}
			n := v.Name()
			if !v.Type().IsRegular() || len(n) != 24 || !strings.HasPrefix(n, "upl_") {
				continue
			}
			if _, e = hex.DecodeString(n[4:]); e != nil {
				continue
			}
			info, e := v.Info()
			if e != nil {
				if errors.Is(e, os.ErrNotExist) {
					continue
				}
				return e
			}
			if !info.ModTime().Before(before) {
				continue
			}
			indexed, e := s.db.UploadIndexed(ctx, n)
			if e != nil {
				return e
			}
			if indexed {
				continue
			}
			if e = root.Remove(n); e == nil {
				rep.SweptTempFiles++
			} else if !errors.Is(e, os.ErrNotExist) {
				return e
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
}
