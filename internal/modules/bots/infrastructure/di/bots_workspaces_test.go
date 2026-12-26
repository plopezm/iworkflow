package di_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// workspaceCatalog lists fixed workspaces, as the composition root does over the workspaces module.
type workspaceCatalog struct {
	refs []outbound.WorkspaceRef
}

func (c workspaceCatalog) ListWorkspaces(context.Context) ([]outbound.WorkspaceRef, error) {
	return c.refs, nil
}

// realTempDir is a fresh folder, named by its real path, as the registry stores a workspace.
func realTempDir(t *testing.T) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return real
}

// TestAssignedWorkspaceIsGrantedAtItsRegisteredPath: an assignment made through the module is what the bot sees, at the path the
// catalog reports now.
func TestAssignedWorkspaceIsGrantedAtItsRegisteredPath(t *testing.T) {
	ctx := context.Background()
	workspace := realTempDir(t)
	catalog := workspaceCatalog{refs: []outbound.WorkspaceRef{{ID: "ws-1", Name: "Main", Path: workspace}}}
	module, err := di.NewModule(dbtest.New(t), realTempDir(t), nil, di.WithWorkspaces(catalog))
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, "http://127.0.0.1:1")
	access, err := models.NewWorkspaceAccess("ws-1", true)
	require.NoError(t, err)

	require.NoError(t, module.Workspaces.Replace(ctx, botID, []models.WorkspaceAccess{access}))
	granted, err := module.Workspaces.Granted(ctx, botID)

	require.NoError(t, err)
	assert.Equal(t, []models.GrantedWorkspace{{WorkspaceID: "ws-1", Name: "Main", Path: workspace, Write: true}}, granted)
}

// TestTheDataFolderCannotBeGivenToABot: a workspace that is the app data folder is refused, and nothing is stored.
func TestTheDataFolderCannotBeGivenToABot(t *testing.T) {
	ctx := context.Background()
	dataDir := realTempDir(t)
	catalog := workspaceCatalog{refs: []outbound.WorkspaceRef{{ID: "ws-data", Name: "Data", Path: dataDir}}}
	module, err := di.NewModule(dbtest.New(t), dataDir, nil, di.WithWorkspaces(catalog))
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, "http://127.0.0.1:1")
	access, err := models.NewWorkspaceAccess("ws-data", false)
	require.NoError(t, err)

	err = module.Workspaces.Replace(ctx, botID, []models.WorkspaceAccess{access})

	assert.ErrorIs(t, err, berrors.ErrWorkspaceRefused)
	granted, err := module.Workspaces.Granted(ctx, botID)
	require.NoError(t, err)
	assert.Empty(t, granted)
}

// A data folder given as a relative path (IWF_HOME set relative) still keeps a workspace outside it assignable.
func TestARelativeDataFolderStillGivesAWorkspaceOutsideIt(t *testing.T) {
	ctx := context.Background()
	workspace := realTempDir(t)
	dataDir := realTempDir(t)
	cwd, err := os.Getwd()
	require.NoError(t, err)
	relative, err := filepath.Rel(cwd, dataDir)
	require.NoError(t, err)
	catalog := workspaceCatalog{refs: []outbound.WorkspaceRef{{ID: "ws-1", Name: "Main", Path: workspace}}}
	module, err := di.NewModule(dbtest.New(t), relative, nil, di.WithWorkspaces(catalog))
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, "http://127.0.0.1:1")
	access, err := models.NewWorkspaceAccess("ws-1", false)
	require.NoError(t, err)

	require.NoError(t, module.Workspaces.Replace(ctx, botID, []models.WorkspaceAccess{access}))
	granted, err := module.Workspaces.Granted(ctx, botID)

	require.NoError(t, err)
	assert.Equal(t, []models.GrantedWorkspace{{WorkspaceID: "ws-1", Name: "Main", Path: workspace, Write: false}}, granted)
}
