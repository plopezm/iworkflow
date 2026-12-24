package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	workspacesmodels "iworkflow/internal/modules/workspaces/domain/models"
)

// fakeWorkspaceLister returns fixed workspaces, or fails.
type fakeWorkspaceLister struct {
	workspaces []workspacesmodels.Workspace
	err        error
}

func (f fakeWorkspaceLister) Execute(context.Context) ([]workspacesmodels.Workspace, error) {
	return f.workspaces, f.err
}

// TestBotWorkspacesReportTheRealPathOfEachWorkspace: the bots judge the folder the guard opens, so a registered path that is a
// link is reported as the folder it leads to. The id and the name are the workspace's own.
func TestBotWorkspacesReportTheRealPathOfEachWorkspace(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	repo := filepath.Join(base, "repo")
	require.NoError(t, os.Mkdir(repo, 0o755))
	link := filepath.Join(base, "repo-link")
	require.NoError(t, os.Symlink(repo, link))
	id, err := workspacesmodels.NewWorkspaceID()
	require.NoError(t, err)

	catalog := &botWorkspaces{list: fakeWorkspaceLister{workspaces: []workspacesmodels.Workspace{{ID: id, Name: "Repo", Path: link}}}}
	refs, err := catalog.ListWorkspaces(context.Background())

	require.NoError(t, err)
	require.Len(t, refs, 1)
	assert.Equal(t, id.String(), refs[0].ID)
	assert.Equal(t, "Repo", refs[0].Name)
	assert.Equal(t, repo, refs[0].Path)
}

// TestBotWorkspacesFailWhenTheWorkspacesCannotBeListed: an unreadable list is an error, never an empty catalog that would hide it.
func TestBotWorkspacesFailWhenTheWorkspacesCannotBeListed(t *testing.T) {
	listErr := errors.New("registry unreadable")
	catalog := &botWorkspaces{list: fakeWorkspaceLister{err: listErr}}

	_, err := catalog.ListWorkspaces(context.Background())

	require.ErrorIs(t, err, listErr)
}
