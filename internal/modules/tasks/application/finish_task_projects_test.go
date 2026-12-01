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

// commitFailingAt records every commit like fakeWorktree and fails the commit of failPath while it is set, so a container
// commit can fail on one repository and be retried. A repository is clean after its first commit: a later commit on it
// makes nothing and reports nothing to commit, as git does on a clean tree.
type commitFailingAt struct {
	*fakeWorktree
	failPath string
	clean    map[string]bool
}

// newCommitFailingAt builds the fake with failPath failing its commit.
func newCommitFailingAt(failPath string) *commitFailingAt {
	return &commitFailingAt{fakeWorktree: &fakeWorktree{}, failPath: failPath, clean: map[string]bool{}}
}

// CommitAll records the commit, fails it for failPath, and answers false for a repository that is already clean.
func (w *commitFailingAt) CommitAll(_ context.Context, path string, message string) (bool, error) {
	w.committed = append(w.committed, path+"|"+message)
	if path == w.failPath {
		return false, werrors.Git("index.lock")
	}
	if w.clean[path] {
		return false, nil
	}
	w.clean[path] = true
	return true, nil
}

// finishMultiProject wires FinishTask over a multi-project lifecycle, with empty attachment and storage fakes.
func finishMultiProject(lifecycle *application.TaskLifecycle, worktrees outbound.Worktree, runtime *fakeRuntime) *application.FinishTask {
	return application.NewFinishTask(lifecycle, worktrees, runtime, application.NewAttachmentCleanup(&fakeAttachments{}, &fakeStorage{}))
}

// Consolidation (T3b): the repositories of a multi-project task are committed in order, each one in its own worktree with
// the same message as a single-project task.
func TestFinishMultiProjectTaskCommitsEveryRepoInOrder(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusIdle)
	worktrees := &fakeWorktree{}

	err := finishMultiProject(multiProjectLifecycle(repo, projects), worktrees, &fakeRuntime{}).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	message := "pi: " + task.Title
	assert.Equal(t, []string{
		containerRepoPath(task.WorktreePath, "demo", ownWorkspace) + "|" + message,
		containerRepoPath(task.WorktreePath, "api", "ws-api") + "|" + message,
	}, worktrees.committed)
	assert.Equal(t, []models.TaskStatus{models.StatusFinishing, models.StatusAwaitingReview}, repo.statuses)
}

// Consolidation (T3b): the agent of a multi-project task is stopped once, and every repository is still committed.
func TestFinishMultiProjectTaskStopsTheAgentOnceAndCommitsEveryRepo(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusRunning)
	worktrees := &fakeWorktree{}
	runtime := &fakeRuntime{running: true}

	err := finishMultiProject(multiProjectLifecycle(repo, projects), worktrees, runtime).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, []models.TaskID{task.ID}, runtime.stopped)
	assert.Len(t, worktrees.committed, 2)
	assert.Equal(t, []models.TaskStatus{models.StatusFinishing, models.StatusAwaitingReview}, repo.statuses)
}

// Consolidation (T3b): a single-project task commits its one worktree exactly once, with the message it always had.
func TestFinishSingleProjectTaskCommitsItsWorktreeOnce(t *testing.T) {
	t.Parallel()
	task, fixture := newFinishFixture(models.StatusIdle)

	err := fixture.useCase().Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, []string{task.WorktreePath + "|pi: " + task.Title}, fixture.worktrees.committed)
}

// Rollback (T3b): when the repositories of the task cannot be read, nothing is committed and the task rolls back with
// the agent in the state the consolidation left it: a live agent that was stopped leaves the task interrupted, a task
// with no live agent goes back to the status it had.
func TestFinishTaskWhoseReposCannotBeReadRollsBackWithTheAgentState(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		status      models.TaskStatus
		running     bool
		wantStatus  models.TaskStatus
		wantStopped int
	}{
		{name: "idle with no live agent is interrupted", status: models.StatusIdle, wantStatus: models.StatusInterrupted},
		{name: "running agent is stopped and the task is interrupted", status: models.StatusRunning, running: true, wantStatus: models.StatusInterrupted, wantStopped: 1},
		{name: "failed task with no live agent keeps its status", status: models.StatusFailed, wantStatus: models.StatusFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			task := newTask(tt.status)
			repo := newFakeRepository(task)
			// No workspace is known, so the primary lookup of TaskRepos fails before any commit.
			lifecycle := application.NewTaskLifecycle(repo, &fakePublisher{}, knownWorkspaces{}, clock)
			worktrees := &fakeWorktree{}
			runtime := &fakeRuntime{running: tt.running}

			err := finishMultiProject(lifecycle, worktrees, runtime).Execute(context.Background(), task.ID)

			require.ErrorIs(t, err, werrors.WorkspaceNotFound(ownWorkspace))
			assert.Empty(t, worktrees.committed)
			assert.Len(t, runtime.stopped, tt.wantStopped)
			assert.Equal(t, []models.TaskStatus{models.StatusFinishing, tt.wantStatus}, repo.statuses)
			require.Len(t, repo.errorTexts, 2)
			require.NotNil(t, repo.errorTexts[1])
			assert.Equal(t, err.Error(), *repo.errorTexts[1])
		})
	}
}

// Rollback (T3b, S5): the first repository fails, so the remaining repositories are not committed and the task rolls
// back like a single-project commit failure.
func TestFinishMultiProjectTaskStopsAtTheFirstFailedCommit(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusIdle)
	worktrees := newCommitFailingAt(containerRepoPath(task.WorktreePath, "demo", ownWorkspace))

	err := finishMultiProject(multiProjectLifecycle(repo, projects), worktrees, &fakeRuntime{}).Execute(context.Background(), task.ID)

	assert.ErrorIs(t, err, werrors.Git("index.lock"))
	assert.Equal(t, []string{
		containerRepoPath(task.WorktreePath, "demo", ownWorkspace) + "|pi: " + task.Title,
	}, worktrees.committed, "the second repository is never committed after a failure")
	assert.Equal(t, []models.TaskStatus{models.StatusFinishing, models.StatusInterrupted}, repo.statuses)
	require.Len(t, repo.errorTexts, 2)
	require.NotNil(t, repo.errorTexts[1])
	assert.Equal(t, err.Error(), *repo.errorTexts[1])
}

// Rollback (T3b, S5): a later repository fails after the first one was committed. The error is returned with the task
// rolled back, and the failing repository is the last one attempted.
func TestFinishMultiProjectTaskRollsBackWhenALaterRepoFails(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusIdle)
	worktrees := newCommitFailingAt(containerRepoPath(task.WorktreePath, "api", "ws-api"))

	err := finishMultiProject(multiProjectLifecycle(repo, projects), worktrees, &fakeRuntime{}).Execute(context.Background(), task.ID)

	assert.ErrorIs(t, err, werrors.Git("index.lock"))
	message := "pi: " + task.Title
	assert.Equal(t, []string{
		containerRepoPath(task.WorktreePath, "demo", ownWorkspace) + "|" + message,
		containerRepoPath(task.WorktreePath, "api", "ws-api") + "|" + message,
	}, worktrees.committed)
	assert.Equal(t, []models.TaskStatus{models.StatusFinishing, models.StatusInterrupted}, repo.statuses)
}

// Retry (T3b): after a partial commit failure the task is interrupted, and a second finish commits the rest. The repository
// that was committed first makes nothing on the retry, which is harmless, and the failing one is committed then.
func TestFinishMultiProjectTaskRetryCommitsTheRestAfterAPartialFailure(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusIdle)
	demo := containerRepoPath(task.WorktreePath, "demo", ownWorkspace)
	api := containerRepoPath(task.WorktreePath, "api", "ws-api")
	worktrees := newCommitFailingAt(api)
	finish := finishMultiProject(multiProjectLifecycle(repo, projects), worktrees, &fakeRuntime{})

	require.Error(t, finish.Execute(context.Background(), task.ID))
	worktrees.failPath = ""
	require.NoError(t, finish.Execute(context.Background(), task.ID))

	message := "pi: " + task.Title
	assert.Equal(t, []string{demo + "|" + message, api + "|" + message, demo + "|" + message, api + "|" + message}, worktrees.committed)
	assert.Equal(t, []models.TaskStatus{models.StatusFinishing, models.StatusInterrupted, models.StatusFinishing, models.StatusAwaitingReview}, repo.statuses)
}
