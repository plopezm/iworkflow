package tasks_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
)

// remoteTaskAwaitingReview is remoteTaskOnNode with the status the sync needs: the task awaits its review, as a finish leaves it.
func remoteTaskAwaitingReview(t *testing.T, f resultFixture) (*Repo, models.Task) {
	t.Helper()
	repo := newRepo(t)
	workspaceID := insertWorkspace(t, repo.DB, f.repo)
	task := newTask(t, workspaceID, "task-1", models.StatusAwaitingReview)
	task.NodeID = f.endpoint.ID
	task.WorktreePath = f.path
	task.Branch = resultBranch
	insertTask(t, repo, task)
	return repo, task
}

// A finish whose copy could not be made leaves the work on the node. The user then edits the node worktree (the work arrives
// after the finish's commit). The retry commits that work first, so the removal is not refused as dirty, and the master copy
// holds it.
func TestResultSyncRetryCommitsWorkThatArrivedAfterTheFinish(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	repo, task := remoteTaskOnNode(t, f)
	state := newMemResultState(repo)
	lifecycle := application.NewTaskLifecycle(repo.Tasks, silentPublisher{}, workspaceLookup{repo: repo}, repo.clock.Now)
	master, worktrees := newMaster(t)
	dead := outbound.NodeEndpoint{ID: f.endpoint.ID, Address: "127.0.0.1:1", Fingerprint: "00", Enabled: true}
	unreachable := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{dead.ID: dead}}, master, worktrees, localWorktreeFor(t, worktrees))
	finish := application.NewFinishTask(lifecycle, f.worktree, syncRuntime{}, application.NewAttachmentCleanup(repo.Attachments, multiProjectStorage{}))
	finish.SetResultSync(application.NewNodeResultSync(lifecycle, f.worktree, unreachable, state, repo.clock.Now))
	require.NoError(t, finish.Execute(context.Background(), task.ID))
	require.Equal(t, models.StatusAwaitingReview, found(t, repo, task.ID).Status)

	f.editOnNode(t, "late.txt", "late\n")
	synced, err := application.NewNodeResultSync(lifecycle, f.worktree, f.remote, state, repo.clock.Now).Execute(context.Background())

	require.NoError(t, err, "the retry commits the late work and the removal goes through")
	assert.Equal(t, 1, synced)
	assert.NoDirExists(t, f.nodeFolder, "the node removed its worktree once the copy held the late work")
	ref, err := outbound.NodeResultRef(f.endpoint.ID, task.ID.String())
	require.NoError(t, err)
	assert.Equal(t, "late", gitCmd(t, f.repo, "show", ref+":late.txt"), "the master copy holds the work that arrived after the finish")
	assert.Empty(t, state.pendingIDs())
}

// The node lost the branch of a task whose worktree it kept, and the master holds the copy of that branch. The sync removes
// the worktree at the head the master holds: the node confirms its worktree is that commit and removes it.
func TestResultSyncOfAWorktreeWhoseBranchIsGoneRemovesItAtTheMasterCopy(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	_, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip")
	require.NoError(t, err)
	repo, task := remoteTaskAwaitingReview(t, f)
	state := newMemResultState(repo)
	require.NoError(t, state.MarkResultPending(context.Background(), task.ID, repo.clock.Now()))
	ref, err := outbound.NodeResultRef(f.endpoint.ID, task.ID.String())
	require.NoError(t, err)
	_, err = f.remote.FetchBranch(f.ctx, f.endpoint.ID, f.repo, f.path, resultBranch, ref)
	require.NoError(t, err)
	head := gitCmd(t, f.nodeFolder, "rev-parse", "HEAD")
	gitCmd(t, f.nodeFolder, "update-ref", "-d", "refs/heads/"+resultBranch)
	lifecycle := application.NewTaskLifecycle(repo.Tasks, silentPublisher{}, workspaceLookup{repo: repo}, repo.clock.Now)

	err = application.NewNodeResultSync(lifecycle, f.worktree, f.remote, state, repo.clock.Now).Sync(context.Background(), task)

	require.NoError(t, err, "the node's worktree is that commit, so it is removed")
	assert.NoDirExists(t, f.nodeFolder)
	assert.Empty(t, state.pendingIDs())
	assert.Equal(t, head, gitCmd(t, f.repo, "rev-parse", ref), "the master keeps the commit it copied, not a new root commit")
	assert.Equal(t, "work", gitCmd(t, f.repo, "show", ref+":edit.txt"), "the master copy is kept")
}

// A branch the node lost keeps its worktree while the worktree holds work the master does not have: the removal is refused as
// dirty against the copy, the worktree and its file are kept, and the task stays pending.
func TestResultSyncOfAGoneBranchKeepsTheWorktreeWithWorkTheCopyLacks(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	_, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip")
	require.NoError(t, err)
	repo, task := remoteTaskAwaitingReview(t, f)
	state := newMemResultState(repo)
	require.NoError(t, state.MarkResultPending(context.Background(), task.ID, repo.clock.Now()))
	ref, err := outbound.NodeResultRef(f.endpoint.ID, task.ID.String())
	require.NoError(t, err)
	_, err = f.remote.FetchBranch(f.ctx, f.endpoint.ID, f.repo, f.path, resultBranch, ref)
	require.NoError(t, err)
	gitCmd(t, f.nodeFolder, "update-ref", "-d", "refs/heads/"+resultBranch)
	f.editOnNode(t, "late.txt", "not in the copy\n")
	lifecycle := application.NewTaskLifecycle(repo.Tasks, silentPublisher{}, workspaceLookup{repo: repo}, repo.clock.Now)

	err = application.NewNodeResultSync(lifecycle, f.worktree, f.remote, state, repo.clock.Now).Sync(context.Background(), task)

	require.Error(t, err, "the worktree differs from the copy, so it is kept")
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "the refusal is retryable, not a failure of the node")
	assert.DirExists(t, f.nodeFolder, "the node keeps the worktree with the late work")
	assert.FileExists(t, filepath.Join(f.nodeFolder, "late.txt"))
	assert.Equal(t, []models.TaskID{task.ID}, state.pendingIDs(), "the task stays pending")
}

// A commit on a worktree whose branch is gone commits nothing: it must not start a new root commit on the unborn HEAD and name
// it after the branch. The branch stays gone.
func TestResultSyncCommitOnAWorktreeWhoseBranchIsGoneCommitsNothing(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	_, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip")
	require.NoError(t, err)
	gitCmd(t, f.nodeFolder, "update-ref", "-d", "refs/heads/"+resultBranch)
	f.editOnNode(t, "late.txt", "late\n")

	committed, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip again")

	require.NoError(t, err, "a gone branch has nothing to commit to, which is not an error")
	assert.False(t, committed)
	assert.NotContains(t, gitCmd(t, f.nodeFolder, "for-each-ref", "refs/heads/"), resultBranch, "the branch is not recreated")
}
