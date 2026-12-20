package models

import (
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// maxIDLength is the longest id, in bytes (ids are ASCII only).
const maxIDLength = 64

// ValidateID accepts only ids that are safe to use as a file name: ASCII letters, digits, '-' and '_', at most 64
// characters. Bot ids name the per-bot memory file, so this is the first check before any path is built.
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
	return nil
}

func isIDByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
}
