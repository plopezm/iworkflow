package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// fakeTaskProjects keeps the editable projects of each task in memory.
type fakeTaskProjects struct {
	stored      map[string][]models.TaskProject
	failReplace bool
	// failList makes ListByTask fail, as a broken store does.
	failList bool
}

func newFakeTaskProjects() *fakeTaskProjects {
	return &fakeTaskProjects{stored: map[string][]models.TaskProject{}}
}

func (f *fakeTaskProjects) Replace(_ context.Context, id models.TaskID, projects []models.TaskProject) error {
	if f.failReplace {
		return errors.New("replace projects failed")
	}
	f.stored[id.String()] = append([]models.TaskProject(nil), projects...)
	return nil
}

func (f *fakeTaskProjects) ListByTask(_ context.Context, id models.TaskID) ([]models.TaskProject, error) {
	if f.failList {
		return nil, errors.New("list projects failed")
	}
	return append([]models.TaskProject(nil), f.stored[id.String()]...), nil
}

// MarkMerged flags the project as merged with its range, as the repository does; an unknown project is an error.
func (f *fakeTaskProjects) MarkMerged(_ context.Context, id models.TaskID, workspaceID string, rng *models.DiffRange) error {
	projects := f.stored[id.String()]
	for index := range projects {
		if projects[index].WorkspaceID == workspaceID {
			projects[index].Merged = true
			projects[index].DiffRange = rng
			return nil
		}
	}
	return werrors.InvalidTaskProject(workspaceID)
}

// RecordRange stores the range of the project and leaves it unmerged, as the repository does; an unknown project is an error.
func (f *fakeTaskProjects) RecordRange(_ context.Context, id models.TaskID, workspaceID string, rng models.DiffRange) error {
	projects := f.stored[id.String()]
	for index := range projects {
		if projects[index].WorkspaceID == workspaceID {
			projects[index].DiffRange = &rng
			return nil
		}
	}
	return werrors.InvalidTaskProject(workspaceID)
}

// ClearRange drops the range of the project and leaves its merged flag alone, as the repository does; an unknown project is an error.
func (f *fakeTaskProjects) ClearRange(_ context.Context, id models.TaskID, workspaceID string) error {
	projects := f.stored[id.String()]
	for index := range projects {
		if projects[index].WorkspaceID == workspaceID {
			projects[index].DiffRange = nil
			return nil
		}
	}
	return werrors.InvalidTaskProject(workspaceID)
}

func createWithProjects(repo *fakeRepository, projects *fakeTaskProjects, known knownWorkspaces) *application.CreateTask {
	create := createWithRelated(repo, newFakeRelatedProjects(), known)
	create.SetTaskProjects(projects)
	return create
}

// The additional editable projects are stored with their base branch, in the order chosen.
func TestCreateTaskStoresProjectsInOrder(t *testing.T) {
	t.Parallel()
	first, second := uuid.NewString(), uuid.NewString()
	repo, projects := newFakeRepository(), newFakeTaskProjects()
	input := newInput("multi")
	input.Projects = []models.TaskProject{{WorkspaceID: second, BaseBranch: "develop"}, {WorkspaceID: first}}

	created, err := createWithProjects(repo, projects, knownWorkspacesWith(first, second)).Execute(context.Background(), input)

	require.NoError(t, err)
	assert.Equal(t, []models.TaskProject{{WorkspaceID: second, BaseBranch: "develop"}, {WorkspaceID: first}}, projects.stored[created.Task.ID.String()])
}

// An unknown project rejects the input before the task row is written.
func TestCreateTaskRejectsUnknownProject(t *testing.T) {
	t.Parallel()
	missing := uuid.NewString()
	repo, projects := newFakeRepository(), newFakeTaskProjects()
	input := newInput("multi")
	input.Projects = []models.TaskProject{{WorkspaceID: missing}}

	_, err := createWithProjects(repo, projects, knownWorkspacesWith()).Execute(context.Background(), input)

	require.ErrorIs(t, err, werrors.WorkspaceNotFound(missing))
	assert.Equal(t, 0, repo.insertCalls)
	assert.Empty(t, projects.stored)
}

// Without a project store the additional projects cannot be kept, so the input is refused before any row is written.
func TestCreateTaskWithProjectsNeedsAProjectStore(t *testing.T) {
	t.Parallel()
	first := uuid.NewString()
	repo := newFakeRepository()
	input := newInput("multi")
	input.Projects = []models.TaskProject{{WorkspaceID: first}}
	create := createWithRelated(repo, newFakeRelatedProjects(), knownWorkspacesWith(first))

	_, err := create.Execute(context.Background(), input)

	require.ErrorIs(t, err, werrors.InvalidTaskProject("los proyectos adicionales no están disponibles"))
	assert.Equal(t, 0, repo.insertCalls)
	assert.Empty(t, repo.tasks)
}

// When the projects cannot be saved the task is not kept.
func TestCreateTaskDeletesTaskWhenProjectsFailToSave(t *testing.T) {
	t.Parallel()
	first := uuid.NewString()
	repo, projects := newFakeRepository(), newFakeTaskProjects()
	projects.failReplace = true
	input := newInput("multi")
	input.Projects = []models.TaskProject{{WorkspaceID: first}}

	_, err := createWithProjects(repo, projects, knownWorkspacesWith(first)).Execute(context.Background(), input)

	require.Error(t, err)
	assert.Empty(t, repo.tasks)
}
