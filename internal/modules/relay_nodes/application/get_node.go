package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/relay_nodes/domain/models"
	"iworkflow/internal/modules/relay_nodes/domain/ports/outbound"
)

// GetNode reads one registered node, with the address and the pinned fingerprint the master dials it with.
type GetNode struct{ repo outbound.NodeRepository }

// NewGetNode builds the use case.
func NewGetNode(repo outbound.NodeRepository) *GetNode { return &GetNode{repo: repo} }

// Execute returns the node. A node that does not exist is reported as the relay_nodes domain errors.ErrNotFound, through the error chain; a
// revoked node is returned too, with Enabled false.
func (u *GetNode) Execute(ctx context.Context, id string) (models.Node, error) {
	node, err := u.repo.Get(ctx, id)
	if err != nil {
		return models.Node{}, fmt.Errorf("get relay node: %w", err)
	}
	return node, nil
}
