package application

import (
	"context"
	"fmt"

	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	"iworkflow/internal/modules/relay_nodes/domain/ports/outbound"
)

// MasterFingerprint reads the fingerprint of this PC's master certificate: the value the user copies into each node.
type MasterFingerprint struct{ identity outbound.MasterIdentity }

// NewMasterFingerprint builds the use case.
func NewMasterFingerprint(identity outbound.MasterIdentity) *MasterFingerprint {
	return &MasterFingerprint{identity: identity}
}

// Execute returns the fingerprint. It fails when the identity cannot be read or is empty, so the card never shows a
// blank value a node could not pin.
func (u *MasterFingerprint) Execute(ctx context.Context) (string, error) {
	fingerprint, err := u.identity.Fingerprint(ctx)
	if err != nil {
		return "", fmt.Errorf("read the master fingerprint: %w", err)
	}
	if fingerprint == "" {
		return "", nerrors.ErrMasterIdentityMissing
	}
	return fingerprint, nil
}
