// Package errors holds the business errors of the relay nodes module.
package errors

import "errors"

// Sentinel errors; callers match them with errors.Is.
var (
	ErrInvalidName        error = errors.New("relay node name must be 1-60 characters")
	ErrInvalidAddress     error = errors.New("relay node address must be host:port with a port in 1-65535")
	ErrInvalidFingerprint error = errors.New("relay node fingerprint must be 64 hexadecimal characters (SHA-256)")
	ErrDuplicate          error = errors.New("a relay node with that name or address already exists")
	ErrNotFound           error = errors.New("relay node not found")
	ErrRepository         error = errors.New("relay node storage failed")
	// ErrMasterIdentityMissing means this PC has no master certificate loaded, so it has no fingerprint to show.
	ErrMasterIdentityMissing error = errors.New("the master relay identity is not loaded")
)
