package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// fakeNodeFiles records the reads and writes of the files of a task worktree on a node.
type fakeNodeFiles struct {
	reads    []string
	writes   []string
	content  models.TaskFileContent
	readErr  error
	writeErr error
}

func (f *fakeNodeFiles) ReadFile(_ context.Context, nodeID string, worktree string, rel string) (models.TaskFileContent, error) {
	f.reads = append(f.reads, nodeID+"|"+worktree+"|"+rel)
	return f.content, f.readErr
}

func (f *fakeNodeFiles) WriteFile(_ context.Context, nodeID string, worktree string, rel string, content string, _ string, _ string) error {
	f.writes = append(f.writes, nodeID+"|"+worktree+"|"+rel+"|"+content)
	return f.writeErr
}

// fakeNodeHost is the worktree host of a node: only CommitAll is answered, the other operations are never reached.
type fakeNodeHost struct {
	outbound.Worktree
	commits []string
	commit  bool
	err     error
}

func (h *fakeNodeHost) CommitAll(_ context.Context, path string, message string) (bool, error) {
	h.commits = append(h.commits, path+"|"+message)
	return h.commit, h.err
}

// fakeNodeWorktrees resolves every node to one host.
type fakeNodeWorktrees struct {
	host *fakeNodeHost
}

func (f fakeNodeWorktrees) ForNode(string) (outbound.Worktree, error) {
	return f.host, nil
}

// nodeRunningTask is a running task whose worktree lives on the node node-1.
func nodeRunningTask() models.Task {
	task := newTask(models.StatusRunning)
	task.NodeID = "node-1"
	return task
}

func TestGetTaskFileOfANodeTaskReadsThroughTheNode(t *testing.T) {
	t.Parallel()
	task := nodeRunningTask()
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	local := &fakeTaskFiles{readErr: errors.New("the master has no such file")}
	nodeFiles := &fakeNodeFiles{content: models.TaskFileContent{Path: "src/a.rs", Content: "fn a() {}"}}
	get := application.NewGetTaskFile(lifecycle, local)
	get.SetNodeFiles(nodeFiles)

	content, err := get.Execute(context.Background(), task.ID, "src/a.rs")

	require.NoError(t, err)
	assert.Equal(t, nodeFiles.content, content)
	assert.Equal(t, []string{"node-1|" + task.WorktreePath + "|src/a.rs"}, nodeFiles.reads)
}

func TestGetTaskFileOfANodeTaskWithoutANodeIsNotReady(t *testing.T) {
	t.Parallel()
	task := nodeRunningTask()
	lifecycle, _ := newLifecycle(newFakeRepository(task))

	_, err := application.NewGetTaskFile(lifecycle, &fakeTaskFiles{}).Execute(context.Background(), task.ID, "src/a.rs")

	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
}

func TestSaveTaskFileOfANodeTaskWritesThroughTheNodeAndCommitsOnIt(t *testing.T) {
	t.Parallel()
	task := nodeRunningTask()
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	local := &fakeTaskFiles{}
	nodeFiles := &fakeNodeFiles{content: models.TaskFileContent{Path: "src/a.rs", Content: "fn a() {}"}}
	host := &fakeNodeHost{commit: true}
	save := application.NewSaveTaskFile(lifecycle, local, &fakeCommitter{})
	save.SetNodeFiles(nodeFiles, fakeNodeWorktrees{host: host})

	saved, err := save.Save(context.Background(), task.ID, "src/a.rs", "fn b() {}", models.FileVersion("fn a() {}"), "")

	require.NoError(t, err)
	assert.Equal(t, models.TaskFileSave{Committed: true}, saved)
	assert.Equal(t, []string{"node-1|" + task.WorktreePath + "|src/a.rs|fn b() {}"}, nodeFiles.writes)
	assert.Equal(t, []string{task.WorktreePath + "|edit src/a.rs from diff view"}, host.commits)
	assert.Empty(t, local.writes, "the master's own copy of the worktree is never written for a node task")
}

// A node that predates the commit route keeps the save and says it did not commit: the file is written, nothing is
// committed, and the save is not an error.
func TestSaveTaskFileOfANodeTaskWithAnOlderNodeSavesWithoutCommit(t *testing.T) {
	t.Parallel()
	task := nodeRunningTask()
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	nodeFiles := &fakeNodeFiles{content: models.TaskFileContent{Path: "src/a.rs", Content: "fn a() {}"}}
	host := &fakeNodeHost{err: werrors.ErrNodeNeedsUpdate}
	save := application.NewSaveTaskFile(lifecycle, &fakeTaskFiles{}, &fakeCommitter{})
	save.SetNodeFiles(nodeFiles, fakeNodeWorktrees{host: host})

	saved, err := save.Save(context.Background(), task.ID, "src/a.rs", "fn b() {}", models.FileVersion("fn a() {}"), "")

	require.NoError(t, err)
	assert.Equal(t, models.TaskFileSave{CommitSkipped: true}, saved)
	assert.Equal(t, []string{"node-1|" + task.WorktreePath + "|src/a.rs|fn b() {}"}, nodeFiles.writes)
}

// A file that changed on the node since the editor loaded it is refused before anything is written, as a local save is.
func TestSaveTaskFileOfANodeTaskRefusesAChangedFile(t *testing.T) {
	t.Parallel()
	task := nodeRunningTask()
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	nodeFiles := &fakeNodeFiles{content: models.TaskFileContent{Path: "src/a.rs", Content: "agent edit"}}
	host := &fakeNodeHost{commit: true}
	save := application.NewSaveTaskFile(lifecycle, &fakeTaskFiles{}, &fakeCommitter{})
	save.SetNodeFiles(nodeFiles, fakeNodeWorktrees{host: host})

	_, err := save.Save(context.Background(), task.ID, "src/a.rs", "mine", models.FileVersion("fn a() {}"), "")

	require.Error(t, err)
	assert.Empty(t, nodeFiles.writes)
	assert.Empty(t, host.commits)
}
