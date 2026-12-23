//go:build linux || darwin

package irelay

import "syscall"

// diskFullError is the error a write returns when the file system has no room left.
func diskFullError() error {
	return syscall.ENOSPC
}
