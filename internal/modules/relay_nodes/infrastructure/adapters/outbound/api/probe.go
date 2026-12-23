// Package api talks to remote irelay nodes over the relay protocol.
package api

import (
	"context"
	"errors"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/modules/relay_nodes/domain/models"
	"iworkflow/internal/modules/relay_nodes/domain/ports/outbound"
)

// Probe checks nodes with the relay handshake, presenting the master identity and pinning the node fingerprint.
type Probe struct {
	master relayproto.Identity
}

var _ outbound.NodeProbe = (*Probe)(nil)

// NewProbe builds the probe for the master identity.
func NewProbe(master relayproto.Identity) *Probe {
	return &Probe{master: master}
}

// Probe dials the node and maps the outcome to a state. It never returns an error: a failure is a state.
func (p *Probe) Probe(ctx context.Context, node models.Node) models.Status {
	client := relayproto.NewClient(p.master, node.Fingerprint())
	defer client.CloseIdleConnections()
	_, err := relayproto.Handshake(ctx, client, "https://"+node.Address())
	status := models.Status{NodeID: node.ID(), State: models.StateOnline}
	var mismatch *relayproto.VersionMismatchError
	switch {
	case err == nil:
	case errors.Is(err, relayproto.ErrFingerprintMismatch):
		status.State, status.Detail = models.StateUntrusted, err.Error()
	case errors.As(err, &mismatch):
		status.State, status.Detail = models.StateIncompatible, mismatch.Error()
	default:
		status.State, status.Detail = models.StateOffline, err.Error()
	}
	return status
}
