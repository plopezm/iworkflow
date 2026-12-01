package tasks_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// Replace stores the projects with their base branch in the given order; a second Replace swaps the whole list.
func TestTaskProjectsReplaceStoresInOrderAndOverwrites(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)

	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.second, BaseBranch: "develop"}, {WorkspaceID: f.first}}))
	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: f.second, BaseBranch: "develop"}, {WorkspaceID: f.first}}, stored)

	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.third}}))
	stored, err = f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: f.third}}, stored)
}

// A task without projects lists none, and an unknown workspace changes nothing.
func TestTaskProjectsEmptyAndUnknownWorkspace(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)

	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Empty(t, stored)

	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.first}}))
	require.Error(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.second}, {WorkspaceID: "no-existe"}}))
	stored, err = f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: f.first}}, stored)
}

// Deleting the task removes its projects (ON DELETE CASCADE).
func TestTaskProjectsAreDeletedWithTheTask(t *testing.T) {
	t.Parallel()
	f := newRelatedFixture(t)
	require.NoError(t, f.repo.Projects.Replace(bg(), f.task.ID, []models.TaskProject{{WorkspaceID: f.first}}))

	_, err := f.repo.DB.ExecContext(bg(), "DELETE FROM tasks WHERE id = ?", f.task.ID.String())
	require.NoError(t, err)

	stored, err := f.repo.Projects.ListByTask(bg(), f.task.ID)
	require.NoError(t, err)
	assert.Empty(t, stored)
}
