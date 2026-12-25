// Package operations contains local administration primitives. A bundle is a
// directory, never an executable archive. Only a fresh destination is accepted.
package operations

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const manifest = "watchpost-backup.json"
const incomplete = ".watchpost-incomplete"

type FileRecord struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type Manifest struct {
	Format int          `json:"format"`
	Files  []FileRecord `json:"files"`
}
type CopyResult struct {
	Operation   string `json:"operation"`
	Applied     bool   `json:"applied"`
	Files       int    `json:"files"`
	Bytes       int64  `json:"bytes"`
	Destination string `json:"destination"`
}

func LockData(dir string) (*os.File, error) {
	if _, e := os.Lstat(filepath.Join(dir, incomplete)); e == nil || !errors.Is(e, os.ErrNotExist) {
		return nil, errors.New("incomplete operation: use a verified data directory")
	}
	f, e := os.OpenFile(filepath.Join(dir, ".watchpost.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = lockFile(f); e != nil {
		_ = f.Close()
		return nil, fmt.Errorf("data directory in use; stop Watchpost before offline maintenance: %w", e)
	}
	return f, nil
}
func retained(p string) bool {
	return p == ".master.key" || p == ".setup.token" || p == "watchpost.sqlite3" || p == "watchpost.sqlite3-wal" || p == "watchpost.sqlite3-journal" || strings.HasPrefix(p, "snapshots/") || strings.HasPrefix(p, "uploads/") || (strings.HasPrefix(p, "blobs/") && !strings.HasPrefix(p, "blobs/tmp/"))
}
func CopyState(source, dest string, restore, apply bool) (res CopyResult, err error) {
	res.Operation = "backup"
	if restore {
		res.Operation = "restore"
	}
	if source == "" || dest == "" {
		return res, errors.New("source and destination are required")
	}
	src, e := filepath.EvalSymlinks(source)
	if e != nil {
		return res, e
	}
	src, e = filepath.Abs(src)
	if e != nil {
		return res, e
	}
	d, e := filepath.Abs(dest)
	if e != nil {
		return res, e
	}
	parent, e := filepath.EvalSymlinks(filepath.Dir(d))
	if e != nil {
		return res, fmt.Errorf("destination parent must already exist: %w", e)
	}
	d = filepath.Join(parent, filepath.Base(d))
	res.Destination = d
	rel, e := filepath.Rel(src, d)
	if e == nil && (rel == "." || filepath.IsLocal(rel)) {
		return res, errors.New("destination must be outside source")
	}
	if _, e = os.Lstat(d); !errors.Is(e, os.ErrNotExist) {
		return res, errors.New("destination must not already exist")
	}
	root, e := os.OpenRoot(src)
	if e != nil {
		return res, e
	}
	defer func() { _ = root.Close() }()
	if _, e = root.Stat("watchpost.sqlite3"); e != nil {
		return res, errors.New("source lacks watchpost.sqlite3")
	}
	if _, e = root.Lstat(incomplete); !errors.Is(e, os.ErrNotExist) {
		return res, errors.New("source is incomplete")
	}
	var wanted map[string]FileRecord
	if restore {
		mi, e := root.Lstat(manifest)
		if e != nil || !mi.Mode().IsRegular() || mi.Size() > 64<<20 {
			return res, errors.New("a regular backup manifest under 64 MiB is required")
		}
		b, e := root.Open(manifest)
		if e != nil {
			return res, fmt.Errorf("missing backup manifest: %w", e)
		}
		var m Manifest
		de := json.NewDecoder(io.LimitReader(b, 64<<20))
		e = de.Decode(&m)
		var extra any
		if e == nil && !errors.Is(de.Decode(&extra), io.EOF) {
			e = errors.New("invalid trailing manifest data")
		}
		_ = b.Close()
		if e != nil || m.Format != 1 || len(m.Files) == 0 {
			return res, errors.New("invalid or unsupported backup manifest")
		}
		wanted = map[string]FileRecord{}
		for _, v := range m.Files {
			if !fs.ValidPath(v.Path) || !retained(v.Path) || len(v.SHA256) != 64 || v.Size < 0 {
				return res, errors.New("invalid manifest entry")
			}
			if _, ok := wanted[v.Path]; ok {
				return res, errors.New("duplicate manifest entry")
			}
			wanted[v.Path] = v
		}
	} else if apply {
		l, e := LockData(src)
		if e != nil {
			return res, e
		}
		defer func() { _ = l.Close() }()
	}
	if apply {
		if e = os.Mkdir(d, 0700); e != nil {
			return res, e
		}
		defer func() {
			if err != nil {
				_ = os.RemoveAll(d)
			}
		}()
		if e = os.WriteFile(filepath.Join(d, incomplete), []byte("incomplete\n"), 0600); e != nil {
			return res, e
		}
	}
	m := Manifest{Format: 1}
	e = fs.WalkDir(root.FS(), ".", func(p string, de fs.DirEntry, we error) error {
		if we != nil {
			return we
		}
		if de.IsDir() {
			if p == "blobs/tmp" || (p != "." && !strings.Contains(p, "/") && p != "blobs" && p != "snapshots" && p != "uploads") {
				return fs.SkipDir
			}
			return nil
		}
		if (p == "blobs" || p == "uploads" || p == "snapshots") && !de.IsDir() {
			return fmt.Errorf("refusing non-directory data root %q", p)
		}
		if !retained(p) {
			return nil
		}
		if !de.Type().IsRegular() {
			return fmt.Errorf("refusing non-regular file %q", p)
		}
		info, e := de.Info()
		if e != nil {
			return e
		}
		record := FileRecord{Path: p, Size: info.Size()}
		res.Files++
		res.Bytes += record.Size
		if !apply && !restore {
			return nil
		}
		in, e := root.Open(filepath.FromSlash(p))
		if e != nil {
			return e
		}
		defer func() { _ = in.Close() }()
		h := sha256.New()
		var w io.Writer = h
		var out *os.File
		if apply {
			dst := filepath.Join(d, filepath.FromSlash(p))
			if e = os.MkdirAll(filepath.Dir(dst), 0700); e != nil {
				return e
			}
			out, e = os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return e
			}
			w = io.MultiWriter(h, out)
		}
		n, e := io.Copy(w, in)
		if out != nil {
			if e == nil {
				e = out.Sync()
			}
			ce := out.Close()
			if e == nil {
				e = ce
			}
		}
		if e != nil {
			return e
		}
		if n != record.Size {
			return errors.New("source changed during copy")
		}
		record.SHA256 = hex.EncodeToString(h.Sum(nil))
		if restore {
			if target, ok := wanted[p]; !ok || target != record {
				return fmt.Errorf("backup verification failed: %s", p)
			}
			delete(wanted, p)
		} else {
			m.Files = append(m.Files, record)
		}
		return nil
	})
	if e != nil {
		return res, e
	}
	if len(wanted) > 0 {
		return res, errors.New("backup is missing files listed in manifest")
	}
	if apply {
		if !restore {
			b, e := json.MarshalIndent(m, "", "  ")
			if e != nil {
				return res, e
			}
			if len(b) > 64<<20 {
				return res, errors.New("backup manifest exceeds 64 MiB")
			}
			if e = os.WriteFile(filepath.Join(d, manifest), b, 0600); e != nil {
				return res, e
			}
		}
		if e = os.Remove(filepath.Join(d, incomplete)); e != nil {
			return res, e
		}
		res.Applied = true
	}
	return res, nil
}
