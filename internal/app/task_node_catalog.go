package app

import (
	"context"
	"fmt"

	relayapp "iworkflow/internal/modules/relay_nodes/application"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// taskNodeCatalog gives the tasks module the irelay nodes a task may run on, through the relay_nodes use case. Only the
// enabled nodes are offered, in the order the registry lists them. A nil list offers none.
type taskNodeCatalog struct {
	list *relayapp.ListNodes
}

var _ tasksoutbound.NodeCatalog = (*taskNodeCatalog)(nil)

// Enabled lists the enabled nodes.
func (c *taskNodeCatalog) Enabled(ctx context.Context) ([]tasksoutbound.NodeOption, error) {
	if c.list == nil {
		return nil, nil
	}
	nodes, err := c.list.Execute(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the relay nodes: %w", err)
	}
	options := make([]tasksoutbound.NodeOption, 0, len(nodes))
	for _, node := range nodes {
		if !node.Enabled() {
			continue
		}
		options = append(options, tasksoutbound.NodeOption{ID: node.ID(), Name: node.Name()})
	}
	return options, nil
}

// Get returns the node when it exists and is enabled.
func (c *taskNodeCatalog) Get(ctx context.Context, id string) (tasksoutbound.NodeOption, bool, error) {
	options, err := c.Enabled(ctx)
	if err != nil {
		return tasksoutbound.NodeOption{}, false, err
	}
	for _, option := range options {
		if option.ID == id {
			return option, true, nil
		}
	}
	return tasksoutbound.NodeOption{}, false, nil
}
