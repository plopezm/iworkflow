package application

import (
	"context"
	"fmt"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// ensureNodeAvailable checks that a task may run on the node. An empty node is this PC and needs no lookup; any other
// node must be an enabled node of the catalog. A missing catalog lists no nodes, so a named node is refused. The check
// writes nothing.
func ensureNodeAvailable(ctx context.Context, catalog outbound.NodeCatalog, nodeID string) error {
	if nodeID == "" {
		return nil
	}
	if catalog == nil {
		return werrors.ErrInvalidNode
	}
	_, enabled, err := catalog.Get(ctx, nodeID)
	if err != nil {
		return fmt.Errorf("check the node of the task: %w", err)
	}
	if !enabled {
		return werrors.ErrInvalidNode
	}
	return nil
}
