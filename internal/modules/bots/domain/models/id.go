package models

import (
	"fmt"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// maxIDLength is the longest id, in bytes (ids are ASCII only).
const maxIDLength = 64

// ValidateID accepts an id only when it is made of ASCII letters, digits, '-' and '_', is at most 64 characters long, and
// is not a name Windows reserves for a device (CON, PRN, AUX, NUL, COM1-COM9, LPT1-LPT9, in any case). The character rule
// is what keeps the id a single file name: no path separator and no dot, so no traversal. The device rule keeps <id>.db
// a valid file name on Windows. ValidateID does not check that the id exists or is unique.
func ValidateID(id string) error {
	switch {
	case id == "":
		return fmt.Errorf("%w: the id is required", berrors.ErrInvalidID)
	case len(id) > maxIDLength:
		return fmt.Errorf("%w: the id is longer than %d characters", berrors.ErrInvalidID, maxIDLength)
	}
	for i := 0; i < len(id); i++ {
		if !isIDByte(id[i]) {
			return fmt.Errorf("%w: %q holds a character that is not a letter, digit, '-' or '_'", berrors.ErrInvalidID, id)
		}
	}
	if isWindowsDeviceName(id) {
		return fmt.Errorf("%w: %q is a name Windows reserves for a device", berrors.ErrInvalidID, id)
	}
	return nil
}

// isWindowsDeviceName reports whether the id is a device name Windows reserves: CON, PRN, AUX, NUL, COM1-COM9 and
// LPT1-LPT9, whatever the case. COM0, COM10, CON1 and similar are ordinary names.
func isWindowsDeviceName(id string) bool {
	upper := strings.ToUpper(id)
	switch upper {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	port := strings.HasPrefix(upper, "COM") || strings.HasPrefix(upper, "LPT")
	return len(upper) == 4 && port && upper[3] >= '1' && upper[3] <= '9'
}

func isIDByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
}
