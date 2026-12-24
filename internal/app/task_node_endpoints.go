package app

import (
	"context"
	"errors"
	"fmt"

	relayapp "iworkflow/internal/modules/relay_nodes/application"
	relayerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// taskNodeEndpoints gives the tasks module the address and the pinned fingerprint of an irelay node, through the relay_nodes
// use case. A node that does not exist is not found; a node that is disabled is found, with Enabled false, and the tasks
// refuse it. A nil use case finds no node.
type taskNodeEndpoints struct {
	get *relayapp.GetNode
}

var _ tasksoutbound.NodeEndpoints = (*taskNodeEndpoints)(nil)

// Lookup reads the node with the identifier.
func (e *taskNodeEndpoints) Lookup(ctx context.Context, id string) (tasksoutbound.NodeEndpoint, bool, error) {
	if e.get == nil {
		return tasksoutbound.NodeEndpoint{}, false, nil
	}
	node, err := e.get.Execute(ctx, id)
	if errors.Is(err, relayerrors.ErrNotFound) {
		return tasksoutbound.NodeEndpoint{}, false, nil
	}
	if err != nil {
		return tasksoutbound.NodeEndpoint{}, false, fmt.Errorf("read the relay node: %w", err)
	}
	return tasksoutbound.NodeEndpoint{
		ID:          node.ID(),
		Name:        node.Name(),
		Address:     node.Address(),
		Fingerprint: node.Fingerprint(),
		Enabled:     node.Enabled(),
	}, true, nil
}
