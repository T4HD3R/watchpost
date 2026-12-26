//go:build linux

package serviceunit

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"golang.org/x/sys/unix"
)

// Notify is a no-op outside a service manager. No cgo or daemon is required.
func Notify(state string) error {
	addr := os.Getenv("NOTIFY_SOCKET")
	if addr == "" {
		return nil
	}
	c, e := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: addr, Net: "unixgram"})
	if e != nil {
		return e
	}
	defer func() { _ = c.Close() }()
	if e = c.SetWriteDeadline(time.Now().Add(time.Second)); e != nil {
		return e
	}
	_, e = c.Write([]byte(state))
	return e
}
func Reloading() error {
	var ts unix.Timespec
	if e := unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts); e != nil {
		return e
	}
	return Notify(fmt.Sprintf("RELOADING=1\nMONOTONIC_USEC=%d", ts.Nano()/1000))
}
func Watchdog(ctx context.Context, healthy func(context.Context) bool) {
	us, e := strconv.ParseInt(os.Getenv("WATCHDOG_USEC"), 10, 64)
	if e != nil || us < 2 || us > int64((24*time.Hour)/time.Microsecond) || os.Getenv("NOTIFY_SOCKET") == "" {
		return
	}
	if p := os.Getenv("WATCHDOG_PID"); p != "" && p != strconv.Itoa(os.Getpid()) {
		return
	}
	d := time.Duration(us) * time.Microsecond / 2
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			probe, cancel := context.WithTimeout(ctx, min(d, time.Second))
			ok := healthy(probe)
			cancel()
			if ok {
				_ = Notify("WATCHDOG=1")
			}
		}
	}
}
