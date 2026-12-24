package di

import (
	"fmt"
	"os"
	"path/filepath"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// WithWorkspaces registers the catalog of the registered workspaces, so the user can assign them to a bot. The composition root
// (internal/app) passes its workspaces through this port; the bots module never imports the workspaces module. Without it no
// workspace can be assigned.
func WithWorkspaces(catalog outbound.WorkspaceCatalog) ModuleOption {
	return func(s *moduleSettings) { s.workspaces = catalog }
}

// workspacePolicy names the folders no workspace may be given to a bot: the app data folder, which holds the bots' databases
// and tokens, and the user's home folder. Both are read through their symbolic links, so a link cannot hide them. A home folder
// that cannot be found is left empty, and the policy then refuses every workspace: it fails closed.
func workspacePolicy(dataDir string) (models.WorkspacePolicy, error) {
	data, err := filepath.EvalSymlinks(dataDir)
	if err != nil {
		return models.WorkspacePolicy{}, fmt.Errorf("resolve the data folder: %w", err)
	}
	policy := models.WorkspacePolicy{DataDir: data}
	home, err := os.UserHomeDir()
	if err != nil {
		return policy, nil
	}
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		policy.Home = resolved
	}
	return policy, nil
}
