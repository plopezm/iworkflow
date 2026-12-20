// Package outbound declares what the relay nodes use cases need from the outside.
package outbound

import (
	"context"
	"time"

	"iworkflow/internal/modules/relay_nodes/domain/models"
)

// NodeRepository stores the registered nodes.
type NodeRepository interface {
	List(ctx context.Context) ([]models.Node, error)
	Get(ctx context.Context, id string) (models.Node, error)
	Save(ctx context.Context, node models.Node) error
	Delete(ctx context.Context, id string) error
	SetEnabled(ctx context.Context, id string, enabled bool) error
}

// NodeProbe checks one node over the relay protocol. It never returns an error for an unreachable node: that is a
// Status with StateOffline.
type NodeProbe interface {
	Probe(ctx context.Context, node models.Node) models.Status
}

// MasterIdentity gives the fingerprint of this PC's master certificate, the value each node pins. It fails when the
// identity is not loaded.
type MasterIdentity interface {
	Fingerprint(ctx context.Context) (string, error)
}

// IDGenerator creates node identifiers.
type IDGenerator interface {
	NewID() string
}

// Clock tells the time.
type Clock interface {
	Now() time.Time
}
