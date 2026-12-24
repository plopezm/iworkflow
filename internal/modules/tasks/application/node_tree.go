//nolint:wrapcheck // Port errors are returned unwrapped: a node refusal's text is the one the user sees.
package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// ListTaskTree lists one folder of the worktree of a task that runs on an irelay node. The tree of a local task is read
// from this PC by the project tree itself, so this use case refuses a task without a node.
type ListTaskTree struct {
	lifecycle *TaskLifecycle
	trees     outbound.NodeTree
}

// NewListTaskTree builds the use case.
func NewListTaskTree(lifecycle *TaskLifecycle, trees outbound.NodeTree) *ListTaskTree {
	return &ListTaskTree{lifecycle: lifecycle, trees: trees}
}

// Execute lists the folder dir (empty is the worktree root) of the repository that project names: its workspace ID, or the
// empty project for the primary repository.
func (u *ListTaskTree) Execute(ctx context.Context, id models.TaskID, project string, dir string) ([]models.NodeTreeEntry, error) {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	if !task.IsRemote() {
		return nil, fmt.Errorf("la tarea %s no corre en un nodo: su árbol se lee en este PC", id.String())
	}
	repo, err := resolveTaskRepo(ctx, u.lifecycle, task, project)
	if err != nil {
		return nil, err
	}
	return u.trees.ListTree(ctx, task.NodeID, repo.WorktreePath, dir)
}
