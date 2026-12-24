package irelay

import "golang.org/x/sys/windows"

// diskFullError is the error a write returns when the volume has no room left.
func diskFullError() error {
	return windows.ERROR_DISK_FULL
}
