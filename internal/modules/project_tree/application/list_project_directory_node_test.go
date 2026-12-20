package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/application"
	"iworkflow/internal/modules/project_tree/domain/models"
)

// fakeNodeDirectories is the listing of a task worktree on its node. It records "scope|relative" for each call.
type fakeNodeDirectories struct {
	contents models.DirectoryContents
	err      error
	calls    []string
}

func (f *fakeNodeDirectories) List(_ context.Context, scope models.ProjectScope, relative string) (models.DirectoryContents, error) {
	f.calls = append(f.calls, scope.Wire()+"|"+relative)
	return f.contents, f.err
}

// nodeRoot is the root of a task that runs on an irelay node: it has a node and no path on this PC.
func nodeRoot() models.WorkspaceRoot {
	return models.WorkspaceRoot{Name: "demo", NodeID: "node-ana"}
}

// A root that names a node is listed through the node, and the local reader never sees it: its empty path would be
// the master's working directory.
func TestListProjectDirectoryOfANodeRootListsThroughTheNode(t *testing.T) {
	scope := models.TaskScope(anyScope().ID())
	contents := models.DirectoryContents{
		Path:    "src",
		Entries: []models.TreeEntry{{Name: "main.rs", Path: "src/main.rs", Kind: models.TreeEntryFile}},
	}
	roots := &fakeWorkspaceRoots{root: nodeRoot()}
	reader := &fakeDirectoryReader{}
	nodes := &fakeNodeDirectories{contents: contents}

	result, err := application.NewListProjectDirectory(roots, reader, nodes).Execute(context.Background(), scope, "src")

	require.NoError(t, err)
	require.Equal(t, models.ProjectDirectory{WorkspaceName: "demo", Contents: contents}, result)
	require.Empty(t, reader.roots, "the local reader must not list a root that lives on a node")
	require.Equal(t, []string{scope.Wire() + "|src"}, nodes.calls)
}

// A local root is listed as before, and the node is never asked for it.
func TestListProjectDirectoryOfALocalRootNeverAsksTheNode(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}
	reader := &fakeDirectoryReader{}
	nodes := &fakeNodeDirectories{}

	_, err := application.NewListProjectDirectory(roots, reader, nodes).Execute(context.Background(), anyScope(), "")

	require.NoError(t, err)
	require.Equal(t, []string{"/tmp/demo"}, reader.roots)
	require.Empty(t, nodes.calls)
}

// An escaping relative path is refused before any node call, so it never reaches the wire.
func TestListProjectDirectoryRefusesAnEscapingPathBeforeTheNode(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: nodeRoot()}
	nodes := &fakeNodeDirectories{}

	_, err := application.NewListProjectDirectory(roots, &fakeDirectoryReader{}, nodes).Execute(context.Background(), models.TaskScope(anyScope().ID()), "../secrets")

	require.Error(t, err)
	require.Empty(t, nodes.calls)
}

// A node root without a node reader fails: nothing falls back to the local reader.
func TestListProjectDirectoryOfANodeRootWithoutANodeReaderFails(t *testing.T) {
	roots := &fakeWorkspaceRoots{root: nodeRoot()}
	reader := &fakeDirectoryReader{}

	_, err := application.NewListProjectDirectory(roots, reader, nil).Execute(context.Background(), models.TaskScope(anyScope().ID()), "")

	require.Error(t, err)
	require.Empty(t, reader.roots)
}
