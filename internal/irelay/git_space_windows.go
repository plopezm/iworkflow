//go:build windows

package irelay

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows"
)

// freeSpaceOf returns the bytes available to the caller on the volume that holds dir.
func freeSpaceOf(dir string) (uint64, error) {
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, fmt.Errorf("encode the upload folder: %w", err)
	}
	var available uint64
	if err := windows.GetDiskFreeSpaceEx(name, &available, nil, nil); err != nil {
		return 0, fmt.Errorf("read the free space of the upload folder: %w", err)
	}
	return available, nil
}

// isDiskFull reports whether err is a write the volume refused because it is full.
func isDiskFull(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL)
}
