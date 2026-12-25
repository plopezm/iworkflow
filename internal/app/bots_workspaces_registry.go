package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"iworkflow/internal/core/gitx"
	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
	workspacesapplication "iworkflow/internal/modules/workspaces/application"
	workspacesmodels "iworkflow/internal/modules/workspaces/domain/models"
)

// botWorkspaceRegistry lets the bots register a folder's repository as a workspace, through the workspaces use cases. The
// bots module reaches them only through its WorkspaceRegistry port, mapped here in the composition root.
type botWorkspaceRegistry struct {
	register *workspacesapplication.RegisterWorkspace
}

var _ botsoutbound.WorkspaceRegistry = (*botWorkspaceRegistry)(nil)

// ResolveRoot returns the real path of the repository root that holds the folder. It reads the folder and changes nothing: a folder
// that is missing, is not absolute, or lies in no repository is refused.
func (r *botWorkspaceRegistry) ResolveRoot(ctx context.Context, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%s is not an absolute path", path)
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return "", fmt.Errorf("the folder %s does not exist", path)
	}
	root, err := gitx.Run(ctx, path, "rev-parse", "--show-toplevel")
	if err != nil {
		// git's own error is kept: its cause (for example "not a git repository") is what the user needs to fix.
		return "", fmt.Errorf("%s is not inside a git repository; create the repository in the app first: %w", path, err)
	}
	if root == "" {
		return "", fmt.Errorf("%s is not inside a git repository; create the repository in the app first", path)
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", root, err)
	}
	return resolved, nil
}

// Register registers root as a workspace called name. The workspaces use case never initializes a folder here: a folder that is
// not a ready repository fails.
func (r *botWorkspaceRegistry) Register(ctx context.Context, root string, name string) (botsoutbound.WorkspaceRef, error) {
	workspace, err := r.register.Execute(ctx, workspacesmodels.NewWorkspace{Name: name, Path: root})
	if err != nil {
		return botsoutbound.WorkspaceRef{}, fmt.Errorf("register workspace: %w", err)
	}
	return botsoutbound.WorkspaceRef{ID: workspace.ID.String(), Name: workspace.Name, Path: workspace.Path}, nil
}
