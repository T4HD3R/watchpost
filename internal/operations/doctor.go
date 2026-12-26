package operations

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/T4HD3R/watchpost/internal/config"
)

type Finding struct {
	Check   string `json:"check"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

func Inspect(cfg config.Config, quick bool) map[string]any {
	checks := []Finding{}
	findings := []string{}
	highest := "pass"
	add := func(id, level, msg string) {
		checks = append(checks, Finding{id, level, msg})
		if level != "pass" {
			findings = append(findings, msg)
		}
		if level == "fail" || (level == "warn" && highest == "pass") {
			highest = level
		}
	}
	if e := cfg.Validate(); e != nil {
		add("configuration", "fail", "Invalid configuration: "+e.Error())
	} else {
		add("configuration", "pass", "Configuration is structurally valid.")
	}
	dir := cfg.DataDir
	st, e := os.Stat(dir)
	switch {
	case os.IsNotExist(e):
		add("data_directory", "warn", "Data directory is not initialized; verify the parent mount before first start.")
		dir = filepath.Dir(dir)
	case e != nil || !st.IsDir():
		add("data_directory", "fail", "Data directory is not readable or not a directory.")
	case runtime.GOOS != "windows" && st.Mode().Perm()&0002 != 0:
		add("data_directory", "fail", "Data directory is world-writable; restrict it to the service identity.")
	default:
		add("data_directory", "pass", "Data directory exists.")
	}
	if info, e := os.Lstat(filepath.Join(cfg.DataDir, ".master.key")); e == nil {
		if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
			add("master_key_permissions", "fail", "Restrict the on-disk master key to a regular service-owned file with mode 0600.")
		} else {
			add("master_key_permissions", "pass", "On-disk master-key metadata is restricted; its contents were not read.")
		}
	} else if !os.IsNotExist(e) {
		add("master_key_permissions", "warn", "Could not inspect master-key metadata.")
	}
	if u, e := url.Parse(cfg.WebOrigin); e != nil || u.Hostname() == "" {
		add("recipient_origin", "warn", "Configure a recipient-facing HTTPS web_origin before issuing external links.")
	} else if u.Scheme != "https" && (u.Scheme != "http" || (u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback())) {
		add("recipient_origin", "fail", "Remote recipient origins must use HTTPS.")
	} else {
		add("recipient_origin", "pass", "Recipient origin uses HTTPS or local loopback.")
	}
	if cfg.Environment == "development" {
		add("environment", "warn", "Use production mode before exposing setup on a network.")
	}
	for _, root := range cfg.WatchRoots {
		if root == "*" {
			add("watch_root", "warn", "Use explicit watch roots rather than filesystem-wide access.")
			continue
		}
		f, e := os.Open(root)
		if e != nil {
			add("watch_root", "warn", "A watch root is missing or inaccessible; check the mount and service permissions.")
			continue
		}
		info, e := f.Stat()
		_ = f.Close()
		if e != nil || !info.IsDir() {
			add("watch_root", "fail", "A watch root is not a readable directory.")
		} else {
			add("watch_root", "pass", "Watch root is readable.")
		}
	}
	for _, p := range cfg.TrustedProxies {
		if _, sub, e := net.ParseCIDR(p); e == nil {
			ones, _ := sub.Mask.Size()
			if ones == 0 {
				add("trusted_proxies", "fail", "Do not trust all clients to supply proxy headers.")
				continue
			}
		}
		add("trusted_proxies", "pass", "Configured proxy entry is not a catch-all range.")
	}
	free, e := availableSpace(dir)
	if e != nil {
		add("disk_space", "warn", "Free space could not be measured on this host.")
	} else if free < int64(64<<20) {
		add("disk_space", "fail", "Less than 64 MiB remains on the storage volume.")
	} else if free < cfg.MaxIngestBytes {
		add("disk_space", "warn", "Available space is less than a single configured maximum upload.")
	} else {
		add("disk_space", "pass", "Volume has space for a maximum-sized upload.")
	}
	_, e = os.Stat(cfg.DBPath())
	dbPresent := e == nil
	if quick && dbPresent {
		if e = quickCheck(cfg.DBPath()); e != nil {
			add("sqlite_quick_check", "fail", "Read-only SQLite integrity check did not complete successfully. Preserve state and verify an offline backup.")
		} else {
			add("sqlite_quick_check", "pass", "SQLite returned ok in read-only mode.")
		}
	} else if quick {
		add("sqlite_quick_check", "warn", "No database exists to check.")
	}
	return map[string]any{"valid": highest != "fail", "severity": highest, "database_present": dbPresent, "checks": checks, "findings": findings, "available_bytes": free, "blob_quota_bytes": cfg.MaxBlobDiskBytes, "mode": "read-only", "environment": cfg.Environment}
}
func quickCheck(path string) error {
	abs, e := filepath.Abs(path)
	if e != nil {
		return e
	}
	p := filepath.ToSlash(abs)
	if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: "mode=ro"}
	db, e := sql.Open("sqlite", u.String())
	if e != nil {
		return e
	}
	defer func() { _ = db.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var result string
	if e = db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&result); e != nil {
		return e
	}
	if result != "ok" {
		return fmt.Errorf("integrity check failed")
	}
	return nil
}
