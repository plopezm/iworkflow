package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// multiProjectTask is a task of ws-1 with one extra project (ws-api) stored, so its container holds two repositories.
func multiProjectTask(t *testing.T, status models.TaskStatus) (models.Task, *fakeRepository, *fakeTaskProjects) {
	t.Helper()
	task := newTask(status)
	projects := newFakeTaskProjects()
	projects.stored[task.ID.String()] = []models.TaskProject{{WorkspaceID: "ws-api", BaseBranch: "develop"}}
	return task, newFakeRepository(task), projects
}

// removalEvents are the removals of a multi-project task: each repository first, then its container.
func removalEvents(task models.Task) []string {
	return []string{
		"remove|" + containerRepoPath(task.WorktreePath, "demo", ownWorkspace),
		"remove|" + containerRepoPath(task.WorktreePath, "api", "ws-api"),
		"container|" + task.WorktreePath,
	}
}

// Discard of a multi-project task removes every repository with the task branch, then the container.
func TestDiscardMultiProjectTaskRemovesEachRepoThenTheContainer(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusAwaitingReview)
	worktrees := &fakeWorktree{}

	err := application.NewDiscardTask(multiProjectLifecycle(repo, projects), worktrees, &fakeRuntime{}).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, []string{
		"/repos/demo|" + containerRepoPath(task.WorktreePath, "demo", ownWorkspace) + "|" + task.Branch,
		"/repos/api|" + containerRepoPath(task.WorktreePath, "api", "ws-api") + "|" + task.Branch,
	}, worktrees.removed)
	assert.Equal(t, removalEvents(task), worktrees.events)
	assert.Equal(t, models.StatusDiscarded, repo.tasks[task.ID].Status)
}

// Discard of a single-project task keeps the Remove arguments of before and never removes a container.
func TestDiscardSingleProjectTaskNeverRemovesAContainer(t *testing.T) {
	t.Parallel()
	task, fixture := newDiscardFixture(models.StatusAwaitingReview)

	err := fixture.useCase().Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, []string{"/repos/demo|" + task.WorktreePath + "|" + task.Branch}, fixture.worktrees.removed)
	assert.Equal(t, []string{"remove|" + task.WorktreePath}, fixture.worktrees.events)
	assert.Empty(t, fixture.worktrees.containerRemoved)
}

// Reset of a multi-project task removes every repository, then the container, before it clears the history.
func TestResetMultiProjectTaskRemovesEachRepoThenTheContainer(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusAwaitingReview)
	worktrees := &fakeWorktree{}

	err := application.NewResetTask(multiProjectLifecycle(repo, projects), worktrees, &fakeRuntime{}).Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, removalEvents(task), worktrees.events)
	assert.Equal(t, 1, repo.resets, "the reset is recorded only after the worktrees are removed")
}

// Deleting a workspace removes, for each closed multi-project task, every repository and then its container.
func TestDeleteWorkspaceTasksRemovesEachRepoOfAClosedMultiProjectTask(t *testing.T) {
	t.Parallel()
	task, repo, projects := multiProjectTask(t, models.StatusMerged)
	remover := &fakeRemover{}

	require.NoError(t, application.NewDeleteWorkspaceTasks(multiProjectLifecycle(repo, projects), remover, &fakeStorage{}).DeleteAll(context.Background(), ownWorkspace))

	assert.Equal(t, []string{
		"/repos/demo|" + containerRepoPath(task.WorktreePath, "demo", ownWorkspace) + "|" + task.Branch,
		"/repos/api|" + containerRepoPath(task.WorktreePath, "api", "ws-api") + "|" + task.Branch,
	}, remover.removed)
	assert.Equal(t, []string{task.WorktreePath}, remover.containerRemoved)
	assert.Empty(t, repo.tasks)
}
