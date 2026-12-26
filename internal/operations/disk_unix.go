//go:build linux || darwin || freebsd

package operations

import "golang.org/x/sys/unix"

func availableSpace(path string) (int64, error) {
	var s unix.Statfs_t
	if e := unix.Statfs(path, &s); e != nil {
		return 0, e
	}
	return int64(float64(s.Bavail) * float64(s.Bsize)), nil
}
