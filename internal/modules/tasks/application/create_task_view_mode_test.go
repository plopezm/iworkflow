package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// fakeViewModes is the default view mode of the user, as the port reports it.
type fakeViewModes struct {
	mode  models.AgentViewMode
	err   error
	calls int
}

func (f *fakeViewModes) Default(_ context.Context) (models.AgentViewMode, error) {
	f.calls++
	return f.mode, f.err
}

func createTask(repo *fakeRepository) *application.CreateTask {
	lifecycle, _ := newLifecycle(repo)
	return application.NewCreateTask(lifecycle, fakeLayout{}, &fakeStarter{}, &fakeAttachments{}, newFakeRelatedProjects(), &fakeStorage{}, newUUID, clock)
}

func TestCreateTaskStoresTheViewModeItIsGiven(t *testing.T) {
	t.Parallel()
	repo := newFakeRepository()
	input := newInput("modo terminal")
	input.ViewMode = models.AgentViewModeTerminal

	created, err := createTask(repo).Execute(context.Background(), input)
	require.NoError(t, err)

	stored, err := repo.Find(context.Background(), created.Task.ID)
	require.NoError(t, err)
	require.NotNil(t, stored)
	assert.Equal(t, models.AgentViewModeTerminal, stored.ViewMode)
}

func TestCreateTaskWithoutViewModeFollowsTheDefault(t *testing.T) {
	t.Parallel()
	repo := newFakeRepository()

	created, err := createTask(repo).Execute(context.Background(), newInput("sigue el global"))
	require.NoError(t, err)

	assert.Empty(t, created.Task.ViewMode, "the default is not copied into the task")
	stored, err := repo.Find(context.Background(), created.Task.ID)
	require.NoError(t, err)
	require.NotNil(t, stored)
	assert.Empty(t, stored.ViewMode)
}

func TestEffectiveViewModeOfATaskWithItsOwnModeIgnoresTheDefault(t *testing.T) {
	t.Parallel()
	lifecycle, _ := newLifecycle(newFakeRepository())
	viewModes := &fakeViewModes{mode: models.AgentViewModeChat}
	lifecycle.WithViewModes(viewModes)

	mode := lifecycle.EffectiveViewMode(context.Background(), models.Task{ViewMode: models.AgentViewModeTerminal})

	assert.Equal(t, models.AgentViewModeTerminal, mode)
	assert.Zero(t, viewModes.calls, "the default is not read when the task has its own mode")
}

func TestEffectiveViewModeFollowsTheDefaultAsItChanges(t *testing.T) {
	t.Parallel()
	lifecycle, _ := newLifecycle(newFakeRepository())
	viewModes := &fakeViewModes{mode: models.AgentViewModeTerminal}
	lifecycle.WithViewModes(viewModes)
	task := models.Task{}

	assert.Equal(t, models.AgentViewModeTerminal, lifecycle.EffectiveViewMode(context.Background(), task))

	viewModes.mode = models.AgentViewModeChat
	assert.Equal(t, models.AgentViewModeChat, lifecycle.EffectiveViewMode(context.Background(), task))
}

func TestEffectiveViewModeFallsBackToChat(t *testing.T) {
	t.Parallel()
	failing, _ := newLifecycle(newFakeRepository())
	failing.WithViewModes(&fakeViewModes{err: errors.New("preferences unavailable")})
	unwired, _ := newLifecycle(newFakeRepository())

	assert.Equal(t, models.AgentViewModeChat, failing.EffectiveViewMode(context.Background(), models.Task{}), "a damaged preference never blocks a task")
	assert.Equal(t, models.AgentViewModeChat, unwired.EffectiveViewMode(context.Background(), models.Task{}))
}
