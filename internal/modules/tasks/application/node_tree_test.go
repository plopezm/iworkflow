package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// fakeNodeTree is the folder listing of a node worktree. It records "node|worktree|dir" for each call.
type fakeNodeTree struct {
	entries []models.NodeTreeEntry
	err     error
	calls   []string
}

func (f *fakeNodeTree) ListTree(_ context.Context, nodeID string, worktree string, dir string) ([]models.NodeTreeEntry, error) {
	f.calls = append(f.calls, nodeID+"|"+worktree+"|"+dir)
	return f.entries, f.err
}

// The tree of a remote task is read from its node, in the worktree of the task.
func TestListTaskTreeReadsTheWorktreeOnTheTaskNode(t *testing.T) {
	task := remoteTask(models.StatusRunning)
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	trees := &fakeNodeTree{entries: []models.NodeTreeEntry{{Name: "app", Path: "app", Directory: true}}}

	entries, err := application.NewListTaskTree(lifecycle, trees).Execute(context.Background(), task.ID, "", "app")

	require.NoError(t, err)
	assert.Equal(t, []models.NodeTreeEntry{{Name: "app", Path: "app", Directory: true}}, entries)
	assert.Equal(t, []string{syncNode + "|" + task.WorktreePath + "|app"}, trees.calls)
}

// A local task has no node to ask: its tree is read from this PC, so the node use case refuses it and never calls the
// node.
func TestListTaskTreeRefusesALocalTaskWithoutCallingTheNode(t *testing.T) {
	task := newTask(models.StatusRunning)
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	trees := &fakeNodeTree{}

	_, err := application.NewListTaskTree(lifecycle, trees).Execute(context.Background(), task.ID, "", "")

	require.Error(t, err)
	assert.Empty(t, trees.calls)
}

// A node that cannot be reached is reported as not ready, the cause kept.
func TestListTaskTreePropagatesNodeNotReady(t *testing.T) {
	task := remoteTask(models.StatusRunning)
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	trees := &fakeNodeTree{err: werrors.ErrNodeNotReady}

	_, err := application.NewListTaskTree(lifecycle, trees).Execute(context.Background(), task.ID, "", "")

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
}

// The port the use case needs is the one the host implements.
var _ outbound.NodeTree = (*fakeNodeTree)(nil)
