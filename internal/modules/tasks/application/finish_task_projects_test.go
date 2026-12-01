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

// commitFailingAt records every commit like fakeWorktree and fails only the commit of failPath, so a container commit
// can fail on one repository and be observed on the ones after it.
type commitFailingAt struct {
	*fakeWorktree
	failPath string
}

func (w commitFailingAt) CommitAll(_ context.Context, path string, message string) (bool, error) {
	w.committed = append(w.committed, path+"|"+message)
	if path == w.failPath {
		return false, werrors.Git("index.lock")
	}
	return true, nil
}

// finishMultiProject wires FinishTask over a multi-project lifecycle, with empty attachment and storage fakes.
func finishMultiProject(lifecycle *application.TaskLifecycle, worktrees outbound.Worktree, runtime *fakeRuntime) *application.FinishTask {
	return application.NewFinishTask(lifecycle, worktrees, runtime, application.NewAttachmentCleanup(&fakeAttachments{}, &fakeStorage{}))
}

// Consolidation (T3b): a multi-project task commits every repository of its container, in order, each one in its own
// worktree with the same message as a single-project task.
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

// Rollback (T3b, S5): the first repository fails, so the remaining repositories are not committed and the task rolls
// back like a single-project commit failure.
func TestFinishMultiProjectTaskStopsAtTheFirstFailedCommit(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusIdle)
	worktrees := commitFailingAt{fakeWorktree: &fakeWorktree{}, failPath: containerRepoPath(task.WorktreePath, "demo", ownWorkspace)}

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
	worktrees := commitFailingAt{fakeWorktree: &fakeWorktree{}, failPath: containerRepoPath(task.WorktreePath, "api", "ws-api")}

	err := finishMultiProject(multiProjectLifecycle(repo, projects), worktrees, &fakeRuntime{}).Execute(context.Background(), task.ID)

	assert.ErrorIs(t, err, werrors.Git("index.lock"))
	message := "pi: " + task.Title
	assert.Equal(t, []string{
		containerRepoPath(task.WorktreePath, "demo", ownWorkspace) + "|" + message,
		containerRepoPath(task.WorktreePath, "api", "ws-api") + "|" + message,
	}, worktrees.committed)
	assert.Equal(t, []models.TaskStatus{models.StatusFinishing, models.StatusInterrupted}, repo.statuses)
}
