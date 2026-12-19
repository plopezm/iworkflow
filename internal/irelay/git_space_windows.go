//go:build windows

package irelay

import (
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
