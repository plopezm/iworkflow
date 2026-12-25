package app

import (
	"context"
	"fmt"
	"path/filepath"

	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
	workspacesmodels "iworkflow/internal/modules/workspaces/domain/models"
)

// botWorkspaceLister is the workspaces use case that lists the registered workspaces.
type botWorkspaceLister interface {
	Execute(ctx context.Context) ([]workspacesmodels.Workspace, error)
}

// botWorkspaces gives the bots the registered workspaces they may be assigned, through the workspaces use cases. The bots
// module reaches them only through its catalog port, mapped here in the composition root.
type botWorkspaces struct {
	list botWorkspaceLister
}

var _ botsoutbound.WorkspaceCatalog = (*botWorkspaces)(nil)

// ListWorkspaces returns every registered workspace. Each path is the real location of the workspace root, read now, so the
// bots judge the folder the guard will open. A path that cannot be resolved (the folder is gone) is kept as registered and
// flagged Missing: the bots cannot reach it, and the guard finds nothing there.
func (b *botWorkspaces) ListWorkspaces(ctx context.Context) ([]botsoutbound.WorkspaceRef, error) {
	workspaces, err := b.list.Execute(ctx)
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	refs := make([]botsoutbound.WorkspaceRef, 0, len(workspaces))
	for _, workspace := range workspaces {
		path := workspace.Path
		real, err := filepath.EvalSymlinks(path)
		if err == nil {
			path = real
		}
		refs = append(refs, botsoutbound.WorkspaceRef{ID: workspace.ID.String(), Name: workspace.Name, Path: path, Missing: err != nil})
	}
	return refs, nil
}
