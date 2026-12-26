//go:build !linux && !darwin && !freebsd && !windows

package operations

import "errors"

func availableSpace(string) (int64, error) {
	return 0, errors.New("filesystem space inspection unavailable on this platform")
}
