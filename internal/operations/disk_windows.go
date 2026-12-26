//go:build windows

package operations

import "golang.org/x/sys/windows"

func availableSpace(path string) (int64, error) {
	p, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return 0, e
	}
	var n uint64
	e = windows.GetDiskFreeSpaceEx(p, &n, nil, nil)
	return int64(n), e
} //nolint:gosec // practical filesystem volumes fit signed 64-bit byte counts.
