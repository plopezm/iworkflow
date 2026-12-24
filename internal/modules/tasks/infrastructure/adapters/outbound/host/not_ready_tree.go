package host

import (
	"context"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// NotReadyNodeTree is the tree port of a composition without irelay nodes: it refuses every node, so the file tree of a
// remote task fails with the typed refusal instead of reading a folder of this PC.
type NotReadyNodeTree struct{}

var _ outbound.NodeTree = NotReadyNodeTree{}

// ListTree refuses the node with werrors.ErrNodeNotReady.
func (NotReadyNodeTree) ListTree(context.Context, string, string, string) ([]models.NodeTreeEntry, error) {
	return nil, werrors.ErrNodeNotReady
}
