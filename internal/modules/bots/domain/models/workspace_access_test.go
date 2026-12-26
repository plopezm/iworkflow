package models_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func TestNewWorkspaceAccessKeepsTheIdAndTheMode(t *testing.T) {
	access, err := models.NewWorkspaceAccess("  ws-1 ", true)
	require.NoError(t, err)
	assert.Equal(t, "ws-1", access.WorkspaceID(), "the id is kept trimmed")
	assert.True(t, access.Write())

	read, err := models.NewWorkspaceAccess("ws-2", false)
	require.NoError(t, err)
	assert.False(t, read.Write(), "read-only is the default: the write flag is off unless set")
}

func TestNewWorkspaceAccessRefusesABlankOrNulId(t *testing.T) {
	for _, id := range []string{"", "   ", "ws\x00"} {
		_, err := models.NewWorkspaceAccess(id, false)
		assert.ErrorIs(t, err, berrors.ErrInvalidWorkspaceAccess, "%q is not a workspace id", id)
	}
}

// TestCheckWorkspacePathRefusesTheDataFolderAndTheHome: a workspace whose path is or contains the app data folder or the
// home folder is refused, and so is one inside the data folder, which holds the bots' databases and tokens.
func TestCheckWorkspacePathRefusesTheDataFolderAndTheHome(t *testing.T) {
	policy := models.WorkspacePolicy{DataDir: "/home/u/.iworkflow", Home: "/home/u"}
	refused := map[string]string{
		"the data folder itself":                 "/home/u/.iworkflow",
		"a folder that contains the data folder": "/home/u",
		"a folder above the home folder":         "/home",
		"the root of the disk":                   "/",
		"a folder inside the data folder":        "/home/u/.iworkflow/bots",
	}
	for name, path := range refused {
		err := models.CheckWorkspacePath(path, policy)
		assert.ErrorIs(t, err, berrors.ErrWorkspaceRefused, "%s (%s) must be refused", name, path)
	}
}

func TestCheckWorkspacePathAllowsAProjectUnderTheHome(t *testing.T) {
	policy := models.WorkspacePolicy{DataDir: "/home/u/.iworkflow", Home: "/home/u"}
	for _, path := range []string{"/home/u/projects/app", "/home/u/.iworkflow2/app", "/home/u/src"} {
		assert.NoError(t, models.CheckWorkspacePath(path, policy), "%s is an ordinary folder", path)
	}
}

func TestCheckWorkspacePathFailsClosed(t *testing.T) {
	assert.Error(t, models.CheckWorkspacePath("/home/u/app", models.WorkspacePolicy{Home: "/home/u"}), "without the data folder nothing is judged safe")
	assert.Error(t, models.CheckWorkspacePath("/home/u/app", models.WorkspacePolicy{DataDir: "/home/u/.iworkflow"}), "without the home folder nothing is judged safe")
	assert.Error(t, models.CheckWorkspacePath("projects/app", models.WorkspacePolicy{DataDir: "/d", Home: "/h"}), "a relative path is refused")
}
