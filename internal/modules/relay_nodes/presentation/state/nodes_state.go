// Package state holds the immutable view models of the relay nodes settings section.
package state

// Row is one registered node as the list shows it.
type Row struct {
	ID          string
	Name        string
	Address     string
	Fingerprint string
	Enabled     bool
	// State is the connection state ("online", "offline", "revoked", "untrusted", "incompatible") or "" while
	// it has not been probed yet.
	State  string
	Detail string
}

// ErrorKey identifies the failure of the last action; the component maps it to a translated text.
type ErrorKey string

// Failures of the add and node actions.
const (
	ErrNone               ErrorKey = ""
	ErrInvalidName        ErrorKey = "invalid-name"
	ErrInvalidAddress     ErrorKey = "invalid-address"
	ErrInvalidFingerprint ErrorKey = "invalid-fingerprint"
	ErrDuplicate          ErrorKey = "duplicate"
	ErrFailed             ErrorKey = "failed"
)

// CardView is everything the card needs: the nodes, the values typed in the form and the last error.
type CardView struct {
	// MasterFingerprint is this PC's fingerprint, the value each node pins; empty when it cannot be read.
	MasterFingerprint string
	Rows              []Row
	Name              string
	Address           string
	Fingerprint       string
	Error             ErrorKey
}
