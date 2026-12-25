package operations

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOfflineRecovery(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	bundle := filepath.Join(root, "bundle")
	out := filepath.Join(root, "restore")
	if err := os.Mkdir(data, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "watchpost.sqlite3"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if r, e := CopyState(data, bundle, false, false); e != nil || r.Files != 1 || r.Applied {
		t.Fatalf("preview: %+v %v", r, e)
	}
	if _, e := os.Stat(bundle); !os.IsNotExist(e) {
		t.Fatal("preview wrote destination")
	}
	l, e := LockData(data)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = CopyState(data, bundle, false, true); e == nil {
		t.Fatal("live backup allowed")
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if _, e = CopyState(data, bundle, false, true); e != nil {
		t.Fatal(e)
	}
	if _, e = CopyState(bundle, out, true, false); e != nil {
		t.Fatal(e)
	}
	if _, e = CopyState(bundle, out, true, true); e != nil {
		t.Fatal(e)
	}
	if _, e = CopyState(bundle, out, true, true); e == nil {
		t.Fatal("overwrote existing restore")
	}
	if err := os.WriteFile(filepath.Join(bundle, "watchpost.sqlite3"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, e = CopyState(bundle, out+"2", true, false); e == nil {
		t.Fatal("accepted damaged bundle")
	}
	if _, e = CopyState(bundle, out+"2", true, true); e == nil {
		t.Fatal("corrupt restore applied")
	}
	if _, e := os.Stat(out + "2"); !os.IsNotExist(e) {
		t.Fatal("failed restore left destination")
	}
}
func TestConfigEditGuard(t *testing.T) {
	p := filepath.Join(t.TempDir(), "selected.yml")
	if e := os.WriteFile(p, []byte("# keep this note\nlog_level: info\n"), 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("WATCHPOST_CONFIG", p)
	preview, e := SetLogLevel("debug", "", false)
	if e != nil {
		t.Fatal(e)
	}
	before, _ := os.ReadFile(p)
	if string(before) != "# keep this note\nlog_level: info\n" {
		t.Fatal("preview wrote")
	}
	if _, e = SetLogLevel("debug", "stale", true); e == nil {
		t.Fatal("stale revision allowed")
	}
	if _, e = SetLogLevel("debug", preview["revision"].(string), true); e != nil {
		t.Fatal(e)
	}
	if _, e = SetLogLevel("warn", preview["revision"].(string), true); e == nil {
		t.Fatal("reused revision allowed")
	}
}
