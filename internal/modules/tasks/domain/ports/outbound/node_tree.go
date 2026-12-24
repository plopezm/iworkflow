package outbound

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
)

// NodeTree lists one folder of a task worktree that lives on an irelay node: the file tree of a remote task (S5). The
// node confines the folder to the worktree and answers forward-slash paths relative to it.
type NodeTree interface {
	// ListTree lists the folder dir of the worktree at worktree on the node nodeID. An empty dir is the worktree root.
	ListTree(ctx context.Context, nodeID string, worktree string, dir string) ([]models.NodeTreeEntry, error)
}
