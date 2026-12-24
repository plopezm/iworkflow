package app

import (
	"context"

	"iworkflow/internal/core/relayproto"
)

// relayMasterIdentity bridges the master certificate loaded at start to the relay nodes card, which shows its
// fingerprint: the value the user copies into each node. The module never imports relayproto for this; it sees only
// the port.
type relayMasterIdentity struct {
	identity relayproto.Identity
}

// newRelayMasterIdentity bridges the identity the master loaded at start.
func newRelayMasterIdentity(identity relayproto.Identity) relayMasterIdentity {
	return relayMasterIdentity{identity: identity}
}

// Fingerprint returns the SHA-256 of the master certificate. The zero identity has an empty fingerprint, which the
// module reports as not loaded.
func (m relayMasterIdentity) Fingerprint(context.Context) (string, error) {
	return m.identity.Fingerprint, nil
}
