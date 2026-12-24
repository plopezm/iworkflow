// Package application holds the use cases of the relay_nodes module.
package application

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"iworkflow/internal/modules/relay_nodes/domain/models"
	"iworkflow/internal/modules/relay_nodes/domain/ports/outbound"
)

// AddNodeInput is what the user types to register a node. The fingerprint is the one irelay prints at start-up.
type AddNodeInput struct {
	Name        string
	Address     string
	Fingerprint string
}

// AddNode registers a node, pinning its certificate fingerprint.
type AddNode struct {
	repo  outbound.NodeRepository
	ids   outbound.IDGenerator
	clock outbound.Clock
}

// NewAddNode builds the use case.
func NewAddNode(repo outbound.NodeRepository, ids outbound.IDGenerator, clock outbound.Clock) *AddNode {
	return &AddNode{repo: repo, ids: ids, clock: clock}
}

// Execute validates the input and stores a new enabled node.
func (u *AddNode) Execute(ctx context.Context, input AddNodeInput) (models.Node, error) {
	node, err := models.NewNode(u.ids.NewID(), input.Name, input.Address, input.Fingerprint, true, u.clock.Now())
	if err != nil {
		return models.Node{}, fmt.Errorf("add relay node: %w", err)
	}
	if err := u.repo.Save(ctx, node); err != nil {
		return models.Node{}, fmt.Errorf("add relay node: %w", err)
	}
	return node, nil
}

// ListNodes returns the registered nodes.
type ListNodes struct{ repo outbound.NodeRepository }

// NewListNodes builds the use case.
func NewListNodes(repo outbound.NodeRepository) *ListNodes { return &ListNodes{repo: repo} }

// Execute lists the nodes in registration order.
func (u *ListNodes) Execute(ctx context.Context) ([]models.Node, error) {
	nodes, err := u.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list relay nodes: %w", err)
	}
	return nodes, nil
}

// RemoveNode forgets a node and its pinned fingerprint.
type RemoveNode struct{ repo outbound.NodeRepository }

// NewRemoveNode builds the use case.
func NewRemoveNode(repo outbound.NodeRepository) *RemoveNode { return &RemoveNode{repo: repo} }

// Execute deletes the node.
func (u *RemoveNode) Execute(ctx context.Context, id string) error {
	if err := u.repo.Delete(ctx, id); err != nil {
		return fmt.Errorf("remove relay node: %w", err)
	}
	return nil
}

// SetNodeEnabled revokes (false) or restores (true) a node without forgetting it.
type SetNodeEnabled struct{ repo outbound.NodeRepository }

// NewSetNodeEnabled builds the use case.
func NewSetNodeEnabled(repo outbound.NodeRepository) *SetNodeEnabled {
	return &SetNodeEnabled{repo: repo}
}

// Execute stores the new enabled flag.
func (u *SetNodeEnabled) Execute(ctx context.Context, id string, enabled bool) error {
	if err := u.repo.SetEnabled(ctx, id, enabled); err != nil {
		return fmt.Errorf("set relay node enabled: %w", err)
	}
	return nil
}

// CheckNodes probes every enabled node concurrently.
type CheckNodes struct {
	repo    outbound.NodeRepository
	probe   outbound.NodeProbe
	timeout time.Duration
}

// NewCheckNodes builds the use case; timeout bounds each node so a hung one never blocks the others.
func NewCheckNodes(repo outbound.NodeRepository, probe outbound.NodeProbe, timeout time.Duration) *CheckNodes {
	return &CheckNodes{repo: repo, probe: probe, timeout: timeout}
}

// Execute returns one status per node, in registry order. A revoked node is reported without being dialed.
func (u *CheckNodes) Execute(ctx context.Context) ([]models.Status, error) {
	nodes, err := u.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("check relay nodes: %w", err)
	}
	statuses := make([]models.Status, len(nodes))
	group, groupCtx := errgroup.WithContext(ctx)
	for i, node := range nodes {
		if !node.Enabled() {
			statuses[i] = models.Status{NodeID: node.ID(), State: models.StateRevoked}
			continue
		}
		group.Go(func() error {
			probeCtx, cancel := context.WithTimeout(groupCtx, u.timeout)
			defer cancel()
			statuses[i] = u.probe.Probe(probeCtx, node)
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, fmt.Errorf("check relay nodes: %w", err)
	}
	return statuses, nil
}
