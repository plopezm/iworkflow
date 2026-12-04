package tasks_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// relatedFixture is a task in backlog plus the workspaces it can relate to.
type relatedFixture struct {
	repo    *Repo
	task    models.Task
	first   string
	second  string
	third   string
	unknown models.TaskID
	ownerWS string
}

func newRelatedFixture(t *testing.T) relatedFixture {
	t.Helper()
	repo := newRepo(t)
	owner := insertWorkspace(t, repo.DB, "/repos/owner")
	task := newTask(t, owner, "uno", models.StatusBacklog)
	insertTask(t, repo, task)
	unknown, err := models.NewTaskID()
	require.NoError(t, err)
	return relatedFixture{
		repo:    repo,
		task:    task,
		first:   insertWorkspace(t, repo.DB, "/repos/a"),
		second:  insertWorkspace(t, repo.DB, "/repos/b"),
		third:   insertWorkspace(t, repo.DB, "/repos/c"),
		unknown: unknown,
		ownerWS: owner,
	}
}

// Replace stores the list in the order given, and ListByTask returns it in that order.
func TestRelatedProjectsReplaceStoresInOrder(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)

	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), f.task.ID, []string{f.third, f.first, f.second}))

	stored, err := f.repo.RelatedProjects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{f.third, f.first, f.second}, stored)
}

// A second Replace swaps the whole list: nothing of the previous one remains.
func TestRelatedProjectsReplaceOverwritesPreviousList(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), f.task.ID, []string{f.first, f.second}))

	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), f.task.ID, []string{f.third}))

	stored, err := f.repo.RelatedProjects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{f.third}, stored)
}

// An empty list clears the related projects of the task.
func TestRelatedProjectsEmptyListClears(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), f.task.ID, []string{f.first}))

	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), f.task.ID, nil))

	stored, err := f.repo.RelatedProjects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Empty(t, stored)
}

// A task that was never stored has no related projects, and listing it is not an error.
func TestRelatedProjectsListOfUnknownTaskIsEmpty(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)

	stored, err := f.repo.RelatedProjects.ListByTask(bg(), f.unknown)
	require.NoError(t, err)
	assert.Empty(t, stored)
}

// A workspace that does not exist fails the whole Replace, and the previous list stays as it was.
func TestRelatedProjectsReplaceWithMissingWorkspaceKeepsPreviousList(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), f.task.ID, []string{f.first}))

	err := f.repo.RelatedProjects.Replace(bg(), f.task.ID, []string{f.second, uuid.NewString()})

	require.Error(t, err)
	stored, listErr := f.repo.RelatedProjects.ListByTask(bg(), f.task.ID)
	require.NoError(t, listErr)
	assert.Equal(t, []string{f.first}, stored, "a failed replace must not leave a partial list")
}

// A task that does not exist cannot receive related projects.
func TestRelatedProjectsReplaceForMissingTaskFails(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)

	err := f.repo.RelatedProjects.Replace(bg(), f.unknown, []string{f.first})

	require.Error(t, err)
	stored, listErr := f.repo.RelatedProjects.ListByTask(bg(), f.unknown)
	require.NoError(t, listErr)
	assert.Empty(t, stored)
}

// Deleting the task removes its related projects.
func TestRelatedProjectsCascadeWhenTaskIsDeleted(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), f.task.ID, []string{f.first, f.second}))

	deleted, err := f.repo.Tasks.DeleteIfBacklog(bg(), f.task.ID)
	require.NoError(t, err)
	require.True(t, deleted)

	stored, err := f.repo.RelatedProjects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Empty(t, stored)
	assertRowCount(t, f.repo, "SELECT COUNT(*) FROM task_related_projects WHERE task_id = ?", f.task.ID.String(), 0)
}

// Deleting a workspace removes the references to it, and keeps the other related projects of the task.
func TestRelatedProjectsCascadeWhenWorkspaceIsDeleted(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), f.task.ID, []string{f.first, f.second}))

	_, err := f.repo.DB.ExecContext(bg(), "DELETE FROM workspaces WHERE id = ?", f.first)
	require.NoError(t, err)

	stored, err := f.repo.RelatedProjects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{f.second}, stored)
}

// The details and the related list change in one transaction: a related workspace that does not exist rolls
// back the new title as well, and the stored list stays as it was.
func TestUpdateDetailsAndRelatedRollsBackTheDetailsWhenARelatedWorkspaceFails(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), f.task.ID, []string{f.first}))

	updated, err := f.repo.Tasks.UpdateDetailsAndRelatedIfBacklog(bg(), f.task.ID, "nuevo", "prompt", models.DefaultTaskPriority, models.ResourceLimits{}, "main", models.TaskAgentOptions{}, "", []string{f.second, uuid.NewString()})

	require.Error(t, err)
	assert.False(t, updated)
	assert.Equal(t, f.task.Title, storedTitle(t, f.repo, f.task.ID), "the details written before the failure are rolled back")
	stored, listErr := f.repo.RelatedProjects.ListByTask(bg(), f.task.ID)
	require.NoError(t, listErr)
	assert.Equal(t, []string{f.first}, stored, "the stored list is not replaced by a partial one")
}

// On success the details and the list both change, and the list keeps the chosen order.
func TestUpdateDetailsAndRelatedChangesBothWhenItSucceeds(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), f.task.ID, []string{f.first}))

	updated, err := f.repo.Tasks.UpdateDetailsAndRelatedIfBacklog(bg(), f.task.ID, "nuevo", "prompt", models.DefaultTaskPriority, models.ResourceLimits{}, "main", models.TaskAgentOptions{}, "", []string{f.third, f.second})

	require.NoError(t, err)
	assert.True(t, updated)
	assert.Equal(t, "nuevo", storedTitle(t, f.repo, f.task.ID))
	stored, listErr := f.repo.RelatedProjects.ListByTask(bg(), f.task.ID)
	require.NoError(t, listErr)
	assert.Equal(t, []string{f.third, f.second}, stored)
}

// A task that left backlog is not changed, and its related list is not touched either.
func TestUpdateDetailsAndRelatedOutsideBacklogChangesNothing(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	running := newTask(t, f.ownerWS, "en curso", models.StatusRunning)
	insertTask(t, f.repo, running)
	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), running.ID, []string{f.first}))

	updated, err := f.repo.Tasks.UpdateDetailsAndRelatedIfBacklog(bg(), running.ID, "no", "prompt", models.DefaultTaskPriority, models.ResourceLimits{}, "main", models.TaskAgentOptions{}, "", []string{f.second})

	require.NoError(t, err)
	assert.False(t, updated)
	assert.Equal(t, "en curso", storedTitle(t, f.repo, running.ID))
	stored, listErr := f.repo.RelatedProjects.ListByTask(bg(), running.ID)
	require.NoError(t, listErr)
	assert.Equal(t, []string{f.first}, stored)
}

// assertRowCount checks the result of a COUNT query with one bound argument.
func assertRowCount(t *testing.T, repo *Repo, query string, arg string, want int) {
	t.Helper()
	var count int
	require.NoError(t, repo.DB.QueryRowContext(context.Background(), query, arg).Scan(&count))
	assert.Equal(t, want, count)
}

// With replaceProjects the details, the related list and the editable projects change together; a failing project row
// rolls all of them back, so a save is never half applied.
func TestUpdateDetailsRelatedAndProjectsRollsEverythingBackWhenAProjectFails(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.RelatedProjects.Replace(bg(), f.task.ID, []string{f.first}))
	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.second, BaseBranch: "develop"}}))

	updated, err := f.repo.Tasks.UpdateDetailsRelatedAndProjectsIfBacklog(bg(), f.task.ID, "nuevo", "prompt", models.DefaultTaskPriority, models.ResourceLimits{}, "main", models.TaskAgentOptions{}, "", []string{f.third}, []models.TaskProject{{WorkspaceID: uuid.NewString()}}, true)

	require.Error(t, err)
	assert.False(t, updated)
	assert.Equal(t, f.task.Title, storedTitle(t, f.repo, f.task.ID), "the details are rolled back")
	related, relErr := f.repo.RelatedProjects.ListByTask(bg(), f.task.ID)
	require.NoError(t, relErr)
	assert.Equal(t, []string{f.first}, related, "the related list is rolled back")
	projects, projErr := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, projErr)
	require.Len(t, projects, 1)
	assert.Equal(t, models.TaskProject{WorkspaceID: f.second, BaseBranch: "develop"}, projects[0], "the projects are rolled back")
}

// Without replaceProjects the stored projects stay as they are, and with it an empty list clears them.
func TestUpdateDetailsRelatedAndProjectsKeepsOrClearsTheProjects(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.second, BaseBranch: "develop"}}))
	update := func(replace bool) {
		updated, err := f.repo.Tasks.UpdateDetailsRelatedAndProjectsIfBacklog(bg(), f.task.ID, "nuevo", "prompt", models.DefaultTaskPriority, models.ResourceLimits{}, "main", models.TaskAgentOptions{}, "", nil, nil, replace)
		require.NoError(t, err)
		require.True(t, updated)
	}

	update(false)
	kept, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Len(t, kept, 1, "the projects stay without replaceProjects")

	update(true)
	cleared, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Empty(t, cleared, "an empty list clears the projects")
}

// A task that left backlog is not touched, projects included, even when the call asks to replace them.
func TestUpdateDetailsRelatedAndProjectsOutsideBacklogKeepsTheStoredProjects(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	running := newTask(t, f.ownerWS, "en curso", models.StatusRunning)
	insertTask(t, f.repo, running)
	require.NoError(t, f.repo.Projects.Replace(bg(), running.ID, []models.TaskProject{{WorkspaceID: f.first, BaseBranch: "develop"}}))

	updated, err := f.repo.Tasks.UpdateDetailsRelatedAndProjectsIfBacklog(bg(), running.ID, "no", "prompt", models.DefaultTaskPriority, models.ResourceLimits{}, "main", models.TaskAgentOptions{}, "", nil, []models.TaskProject{{WorkspaceID: f.second}}, true)

	require.NoError(t, err)
	assert.False(t, updated)
	assert.Equal(t, "en curso", storedTitle(t, f.repo, running.ID))
	projects, listErr := f.repo.Projects.ListByTask(bg(), running.ID)
	require.NoError(t, listErr)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: f.first, BaseBranch: "develop"}}, projects)
}
