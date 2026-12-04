package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// storedProject is a project already stored for a task in the fake repository.
var storedProject = models.TaskProject{WorkspaceID: "11111111-1111-4111-8111-111111111111", BaseBranch: "develop"}

func updateKeepingProjects(t *testing.T) (*fakeRepository, models.Task) {
	t.Helper()
	task := newTask(models.StatusBacklog)
	repo := newFakeRepository(task)
	repo.projectsByTask[task.ID] = []models.TaskProject{storedProject}
	return repo, task
}

// An input that carries the projects (the edit form) with an empty list clears the stored ones.
func TestUpdateWithAnEmptyProjectListClearsTheStoredProjects(t *testing.T) {
	t.Parallel()
	repo, task := updateKeepingProjects(t)
	input := baseUpdate("x", "y")
	input.ReplaceProjects = true

	_, err := updateUseCase(repo, &fakeAttachments{}, &fakeStorage{}).Execute(context.Background(), task.ID, input)

	require.NoError(t, err)
	assert.Empty(t, repo.projectsByTask[task.ID])
}

// An input that does not know about the projects (the JSON API) leaves the stored ones alone.
func TestUpdateWithoutReplaceProjectsKeepsTheStoredProjects(t *testing.T) {
	t.Parallel()
	repo, task := updateKeepingProjects(t)

	_, err := updateUseCase(repo, &fakeAttachments{}, &fakeStorage{}).Execute(context.Background(), task.ID, baseUpdate("x", "y"))

	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{storedProject}, repo.projectsByTask[task.ID])
}

// A failing write changes neither the details nor the projects: the repository does both in one transaction.
func TestUpdateThatFailsToWriteLeavesTheStoredProjects(t *testing.T) {
	t.Parallel()
	repo, task := updateKeepingProjects(t)
	repo.updateDetailsRelatedErr = errors.New("write failed")
	input := baseUpdate("editada", "prompt")
	input.ReplaceProjects = true

	_, err := updateUseCase(repo, &fakeAttachments{}, &fakeStorage{}).Execute(context.Background(), task.ID, input)

	require.ErrorIs(t, err, repo.updateDetailsRelatedErr)
	assert.Equal(t, []models.TaskProject{storedProject}, repo.projectsByTask[task.ID])
	assert.Equal(t, task.Title, repo.tasks[task.ID].Title)
}
