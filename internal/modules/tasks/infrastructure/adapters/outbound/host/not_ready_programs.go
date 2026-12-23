package host

import (
	"context"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// NotReadyNodePrograms is the probe of a composition without irelay nodes: it refuses every node, so a remote task is never
// started on a node whose programs are not known.
type NotReadyNodePrograms struct{}

var _ outbound.NodePrograms = NotReadyNodePrograms{}

// Programs refuses the node with werrors.ErrNodeNotReady: no node is reachable in this composition.
func (NotReadyNodePrograms) Programs(context.Context, string) (outbound.NodeProgramSet, error) {
	return outbound.NodeProgramSet{}, werrors.ErrNodeNotReady
}
