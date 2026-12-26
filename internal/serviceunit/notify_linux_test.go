//go:build linux

package serviceunit

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDatagrams(t *testing.T) {
	addr := filepath.Join(t.TempDir(), "notify")
	s, e := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: addr, Net: "unixgram"})
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = s.Close() }()
	t.Setenv("NOTIFY_SOCKET", addr)
	read := func(prefix string) {
		t.Helper()
		_ = s.SetReadDeadline(time.Now().Add(time.Second))
		var b [256]byte
		n, _, e := s.ReadFromUnix(b[:])
		if e != nil || !strings.HasPrefix(string(b[:n]), prefix) {
			t.Fatalf("expected %q, received %q (%v)", prefix, b[:n], e)
		}
	}
	for _, msg := range []string{"READY=1", "STOPPING=1"} {
		if e := Notify(msg); e != nil {
			t.Fatal(e)
		}
		read(msg)
	}
	if e = Reloading(); e != nil {
		t.Fatal(e)
	}
	read("RELOADING=1\nMONOTONIC_USEC=")
	t.Setenv("WATCHDOG_USEC", "20000")
	t.Setenv("WATCHDOG_PID", "")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); Watchdog(ctx, func(context.Context) bool { return true }) }()
	read("WATCHDOG=1")
	cancel()
	<-done
	if _, e = os.Stat(addr); e != nil {
		t.Fatal(e)
	}
}
