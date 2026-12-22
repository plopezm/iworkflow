package application

import (
	"context"
	"fmt"

	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	"iworkflow/internal/modules/relay_nodes/domain/ports/outbound"
)

// MasterFingerprint reads the fingerprint of this PC's master certificate: the value the user copies into each node.
// It is the only place that gives meaning to "not loaded": a nil port or an empty fingerprint both become
// nerrors.ErrMasterIdentityMissing. The port and the composition root never define that state themselves.
type MasterFingerprint struct{ identity outbound.MasterIdentity }

// NewMasterFingerprint builds the use case.
func NewMasterFingerprint(identity outbound.MasterIdentity) *MasterFingerprint {
	return &MasterFingerprint{identity: identity}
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
