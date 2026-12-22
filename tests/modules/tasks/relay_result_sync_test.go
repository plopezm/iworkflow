package tasks_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
)

// memResultState keeps the pending result ids in memory, for the assertions. The mark is also written to the task row, as
// the storage of the state does: the sync reads the mark from the row before it removes a node worktree. The tasks it lists
// are loaded from the repository, as the storage would return them.
type memResultState struct {
	mu      sync.Mutex
	repo    *Repo
	pending map[models.TaskID]struct{}
}

func newMemResultState(repo *Repo) *memResultState {
	return &memResultState{repo: repo, pending: make(map[models.TaskID]struct{})}
}

func (s *memResultState) MarkResultPending(ctx context.Context, id models.TaskID, since time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.repo.Tasks.MarkResultPending(ctx, id, since); err != nil {
		return err
	}
	s.pending[id] = struct{}{}
	return nil
}

func (s *memResultState) ClearResultPending(ctx context.Context, id models.TaskID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.repo.Tasks.ClearResultPending(ctx, id); err != nil {
		return err
	}
	delete(s.pending, id)
	return nil
}

func (s *memResultState) ListResultPending(ctx context.Context) ([]models.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tasks := make([]models.Task, 0, len(s.pending))
	for id := range s.pending {
		task, err := s.repo.Tasks.Find(ctx, id)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, *task)
	}
	return tasks, nil
}

// pendingIDs returns the ids still pending, for the assertions.
func (s *memResultState) pendingIDs() []models.TaskID {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]models.TaskID, 0, len(s.pending))
	for id := range s.pending {
		ids = append(ids, id)
	}
	return ids
}

// syncRuntime is an agent that is not running, so the finish has nothing to stop.
type syncRuntime struct {
	outbound.AgentRuntime
}

func (syncRuntime) IsRunning(context.Context, models.TaskID) bool { return false }

// remoteTaskOnNode stores in the master database a task that runs in the worktree of the fixture, on its node.
func remoteTaskOnNode(t *testing.T, f resultFixture) (*Repo, models.Task) {
	t.Helper()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, f.repo)
	task := newTask(t, workspaceID, "task-1", models.StatusIdle)
	task.NodeID = f.endpoint.ID
	task.WorktreePath = f.path
	task.Branch = resultBranch
	insertTask(t, repo, task)
	return repo, task
}

// Finishing a remote task commits its work on the node, the master takes the copy under its result ref, the node removes
// its worktree, and the task waits for review with nothing pending.
func TestResultSyncFinishOfARemoteTaskCopiesThenCleansTheNode(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	repo, task := remoteTaskOnNode(t, f)
	state := newMemResultState(repo)
	lifecycle := application.NewTaskLifecycle(repo.Tasks, silentPublisher{}, workspaceLookup{repo: repo}, repo.clock.Now)
	sync := application.NewNodeResultSync(lifecycle, f.worktree, f.remote, state, repo.clock.Now)
	finish := application.NewFinishTask(lifecycle, f.worktree, syncRuntime{}, application.NewAttachmentCleanup(repo.Attachments, multiProjectStorage{}))
	finish.SetResultSync(sync)

	require.NoError(t, finish.Execute(context.Background(), task.ID))

	ref, err := outbound.NodeResultRef(f.endpoint.ID, task.ID.String())
	require.NoError(t, err)
	assert.Equal(t, "work", gitCmd(t, f.repo, "show", ref+":edit.txt"), "the master holds the node's work under the result ref")
	assert.Equal(t, "pi: task-1", gitCmd(t, f.repo, "log", "-1", "--format=%s", ref), "the WIP commit is the node's")
	assert.NoDirExists(t, f.nodeFolder, "the node removed its worktree after the master confirmed the copy")
	assert.Equal(t, models.StatusAwaitingReview, found(t, repo, task.ID).Status)
	assert.Empty(t, state.pendingIDs(), "the result is no longer pending")
}

// A node that cannot be reached when the copy is due keeps the task pending: the finish still awaits review, no copy is
// written, and the node keeps its worktree for the retry.
func TestResultSyncFinishWithAnUnreachableNodeKeepsTheResultPending(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	repo, task := remoteTaskOnNode(t, f)
	state := newMemResultState(repo)
	master, worktrees := newMaster(t)
	dead := outbound.NodeEndpoint{ID: f.endpoint.ID, Address: "127.0.0.1:1", Fingerprint: "00", Enabled: true}
	unreachable := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{dead.ID: dead}}, master, worktrees, localWorktreeFor(t, worktrees))
	lifecycle := application.NewTaskLifecycle(repo.Tasks, silentPublisher{}, workspaceLookup{repo: repo}, repo.clock.Now)
	sync := application.NewNodeResultSync(lifecycle, f.worktree, unreachable, state, repo.clock.Now)
	finish := application.NewFinishTask(lifecycle, f.worktree, syncRuntime{}, application.NewAttachmentCleanup(repo.Attachments, multiProjectStorage{}))
	finish.SetResultSync(sync)

	require.NoError(t, finish.Execute(context.Background(), task.ID), "the finish succeeds although the copy is pending")

	assert.Equal(t, models.StatusAwaitingReview, found(t, repo, task.ID).Status)
	assert.Equal(t, []models.TaskID{task.ID}, state.pendingIDs(), "the result stays pending")
	assert.DirExists(t, f.nodeFolder, "the node keeps its worktree until the copy is confirmed")
	assert.Empty(t, gitCmd(t, f.repo, "for-each-ref", "refs/relay"), "no copy is written")

	// The retry, once the node answers, completes the sync from the pending state.
	synced, err := application.NewNodeResultSync(lifecycle, f.worktree, f.remote, state, repo.clock.Now).Execute(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, synced)
	assert.NoDirExists(t, f.nodeFolder)
	assert.Empty(t, state.pendingIDs())
}

// HasResult answers from the master repository only: no copy before the fetch, the copy after it.
func TestResultSyncHasResultReadsOnlyTheMasterCopy(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	_, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip")
	require.NoError(t, err)
	ref, err := outbound.NodeResultRef(f.endpoint.ID, "task-1")
	require.NoError(t, err)

	held, err := f.remote.HasResult(context.Background(), f.repo, ref)
	require.NoError(t, err)
	assert.False(t, held, "the master holds no copy before the fetch")

	_, err = f.remote.FetchBranch(f.ctx, f.endpoint.ID, f.repo, f.path, resultBranch, ref)
	require.NoError(t, err)
	held, err = f.remote.HasResult(context.Background(), f.repo, ref)
	require.NoError(t, err)
	assert.True(t, held, "the master holds the copy after the fetch")

	_, err = f.remote.HasResult(context.Background(), f.repo, "refs/heads/main")
	assert.Error(t, err, "only the result refs are read")
}

// A node worktree deleted by hand, with no copy on the master, is never taken for synced: the sync fails, the task stays
// pending, and the master repository gets no copy.
func TestResultSyncMissingWorktreeWithoutACopyIsNotSynced(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	repo, task := remoteTaskOnNode(t, f)
	state := newMemResultState(repo)
	require.NoError(t, state.MarkResultPending(context.Background(), task.ID, repo.clock.Now()))
	require.NoError(t, os.RemoveAll(f.nodeFolder))
	lifecycle := application.NewTaskLifecycle(repo.Tasks, silentPublisher{}, workspaceLookup{repo: repo}, repo.clock.Now)

	// Sync is called directly: the sweep only takes tasks that await review, and this one is still idle in the fixture.
	err := application.NewNodeResultSync(lifecycle, f.worktree, f.remote, state, repo.clock.Now).Sync(context.Background(), task)

	assert.Error(t, err, "the work is gone from the node and the master has no copy")
	assert.Equal(t, []models.TaskID{task.ID}, state.pendingIDs(), "the task stays pending")
	assert.Empty(t, gitCmd(t, f.repo, "for-each-ref", "refs/relay"))
}
