package app

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	projecttreemodels "iworkflow/internal/modules/project_tree/domain/models"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
)

// A task that runs on an irelay node has a terminal target that names the node, although it has no worktree on this PC:
// the terminal module routes the open to the node.
func TestTaskTargetNamesTheNodeOfARemoteTask(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	task := createTask(t, application, workspace)
	stored, err := application.tasks.Lifecycle.Repository().SetNodeIfBacklog(ctx, task.ID, "node-ana")
	require.NoError(t, err)
	require.True(t, stored)
	id, err := uuid.Parse(task.ID.String())
	require.NoError(t, err)

	target, err := taskTargets(application.tasks.Get)(ctx, id)

	require.NoError(t, err)
	require.NotNil(t, target)
	assert.Equal(t, "node-ana", target.NodeID)
	assert.Equal(t, workspaceUUID(t, workspace), target.WorkspaceID)
	assert.Empty(t, target.Path, "the worktree of a remote task is not on this PC")
}

// The root of a task that runs on a node names the node and has no path on this PC: the file tree of the task is read
// from the node, never from a local folder (an empty path would be the working directory of the master).
func TestTaskRootOfARemoteTaskNamesItsNode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	task := createTask(t, application, workspace)
	stored, err := application.tasks.Lifecycle.Repository().SetNodeIfBacklog(ctx, task.ID, "node-ana")
	require.NoError(t, err)
	require.True(t, stored)
	id, err := uuid.Parse(task.ID.String())
	require.NoError(t, err)

	root, err := (&taskRootLookup{get: application.tasks.Get}).Find(ctx, id)

	require.NoError(t, err)
	require.NotNil(t, root)
	assert.Equal(t, "node-ana", root.NodeID)
	assert.Empty(t, root.Path, "a remote task has no local path")
}

// A local task keeps its worktree as the root, with no node: the tree of a local task is unchanged.
func TestTaskRootOfALocalTaskIsItsWorktreeWithNoNode(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	application := composeWithTasks(t)
	workspace := registerRepository(t, application)
	task := startTask(t, application, createTask(t, application, workspace))
	id, err := uuid.Parse(task.ID.String())
	require.NoError(t, err)

	root, err := (&taskRootLookup{get: application.tasks.Get}).Find(ctx, id)

	require.NoError(t, err)
	require.NotNil(t, root)
	assert.Empty(t, root.NodeID)
	assert.Equal(t, task.WorktreePath, root.Path)
}

// fakeTaskTree is the node listing of a task: it records "task|project|dir" for each call.
type fakeTaskTree struct {
	entries []tasksmodels.NodeTreeEntry
	err     error
	calls   []string
}

func (f *fakeTaskTree) Execute(_ context.Context, id tasksmodels.TaskID, project string, dir string) ([]tasksmodels.NodeTreeEntry, error) {
	f.calls = append(f.calls, id.String()+"|"+project+"|"+dir)
	return f.entries, f.err
}

// The tree bridge reads the folder of the task on its node and maps the entries to the tree of the project_tree module.
func TestTaskTreeBridgeListsTheNodeFolderOfTheTask(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	list := &fakeTaskTree{entries: []tasksmodels.NodeTreeEntry{
		{Name: "src", Path: "src/lib", Directory: true},
		{Name: "a.txt", Path: "src/a.txt"},
	}}

	contents, err := (&taskTreeBridge{list: list}).List(context.Background(), projecttreemodels.TaskScope(id), "src")

	require.NoError(t, err)
	assert.Equal(t, "src", contents.Path)
	assert.Equal(t, []projecttreemodels.TreeEntry{
		{Name: "src", Path: "src/lib", Kind: projecttreemodels.TreeEntryDirectory},
		{Name: "a.txt", Path: "src/a.txt", Kind: projecttreemodels.TreeEntryFile},
	}, contents.Entries)
	assert.Equal(t, []string{tasksmodels.TaskIDFromUUID(id).String() + "||src"}, list.calls)
}

// A node that cannot be reached fails the listing with its typed refusal, so the tree shows the cause.
func TestTaskTreeBridgePropagatesANodeFailure(t *testing.T) {
	t.Parallel()
	list := &fakeTaskTree{err: werrors.ErrNodeNotReady}

	_, err := (&taskTreeBridge{list: list}).List(context.Background(), projecttreemodels.TaskScope(uuid.New()), "")

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
}
