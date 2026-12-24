package di_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// linkingCatalog reports a registered folder as the real path it leads to now, as the composition root does: a folder
// replaced by a link is reported as the folder the link points to.
type linkingCatalog struct {
	registered string
}

func (c linkingCatalog) ListWorkspaces(context.Context) ([]outbound.WorkspaceRef, error) {
	path := c.registered
	if real, err := filepath.EvalSymlinks(c.registered); err == nil {
		path = real
	}
	return []outbound.WorkspaceRef{{ID: "ws-1", Name: "Main", Path: path}}, nil
}

// TestAReplacedWorkspaceFolderGrantsNothing: a workspace assigned at its folder, whose folder is then replaced by a link to a
// private directory, is no longer granted, and the settings screen does not show it as assigned. The assignment stays stored,
// but it grants only while the folder still resolves to the real path recorded at the assignment.
func TestAReplacedWorkspaceFolderGrantsNothing(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	workspace := filepath.Join(base, "main")
	require.NoError(t, os.Mkdir(workspace, 0o755))
	module, err := di.NewModule(dbtest.New(t), realTempDir(t), nil, di.WithWorkspaces(linkingCatalog{registered: workspace}))
	require.NoError(t, err)
	botID := scheduleBot(t, ctx, module, "http://127.0.0.1:1")
	access, err := models.NewWorkspaceAccess("ws-1", true)
	require.NoError(t, err)
	require.NoError(t, module.Workspaces.Replace(ctx, botID, []models.WorkspaceAccess{access}))
	before, err := module.Workspaces.Granted(ctx, botID)
	require.NoError(t, err)
	require.Len(t, before, 1, "the assigned folder is granted before it is replaced")

	private := realTempDir(t)
	writeSecret(t, filepath.Join(private, "secret.txt"))
	require.NoError(t, os.RemoveAll(workspace))
	require.NoError(t, os.Symlink(private, workspace))

	granted, err := module.Workspaces.Granted(ctx, botID)
	require.NoError(t, err)
	assert.Empty(t, granted, "the folder now leads to a private directory: nothing is granted")
	assigned, err := module.Workspaces.Assigned(ctx, botID)
	require.NoError(t, err)
	assert.Empty(t, assigned, "the settings screen does not tick the replaced workspace as active")
}

// writeSecret creates a file with some content.
func writeSecret(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte("private"), 0o600))
}
