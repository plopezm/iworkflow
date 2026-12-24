//go:build linux || darwin

package irelay

import (
	"errors"
	"fmt"
	"syscall"
)

// freeSpaceOf returns the bytes available to unprivileged users on the file system that holds dir.
func freeSpaceOf(dir string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0, fmt.Errorf("read the free space of the upload folder: %w", err)
	}
	return uint64(stat.Bavail) * uint64(stat.Bsize), nil //nolint:gosec // block counts are non-negative on these platforms
}

// isDiskFull reports whether err is a write the file system refused for lack of room, or for the user's quota.
func isDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}
