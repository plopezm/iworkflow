package application

import (
	"context"
	"fmt"
	"reflect"

	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	"iworkflow/internal/modules/relay_nodes/domain/ports/outbound"
)

// MasterFingerprint reads the fingerprint of this PC's master certificate: the value the user copies into each node.
// It is the only place that gives meaning to "not loaded": a nil port or an empty fingerprint both become
// nerrors.ErrMasterIdentityMissing. The port and the composition root never define that state themselves.
type MasterFingerprint struct{ identity outbound.MasterIdentity }

// NewMasterFingerprint builds the use case. A nil port, or a nil pointer held by the port, is stored as no port at all, so
// the not-loaded state has one form.
func NewMasterFingerprint(identity outbound.MasterIdentity) *MasterFingerprint {
	if isNilPort(identity) {
		identity = nil
	}
	return &MasterFingerprint{identity: identity}
}

// isNilPort reports whether the port is nil, or holds a nil pointer (or another nilable value) of its concrete type.
func isNilPort(identity outbound.MasterIdentity) bool {
	if identity == nil {
		return true
	}
	value := reflect.ValueOf(identity)
	switch value.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.Interface:
		return value.IsNil()
	default:
		return false
	}
}

// Execute returns the fingerprint. It fails when the identity cannot be read or is empty, so the card never shows a
// blank value a node could not pin.
func (u *MasterFingerprint) Execute(ctx context.Context) (string, error) {
	if u.identity == nil {
		return "", nerrors.ErrMasterIdentityMissing
	}
	fingerprint, err := u.identity.Fingerprint(ctx)
	if err != nil {
		return "", fmt.Errorf("read the master fingerprint: %w", err)
	}
	if fingerprint == "" {
		return "", nerrors.ErrMasterIdentityMissing
	}
	return fingerprint, nil
}
