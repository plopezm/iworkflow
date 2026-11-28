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

// createWithViewModes wires CreateTask over the fakes with the given default view mode port.
func createWithViewModes(repo *fakeRepository, viewModes *fakeViewModes) *application.CreateTask {
	lifecycle, _ := newLifecycle(repo)
	return application.NewCreateTask(lifecycle, fakeLayout{}, &fakeStarter{}, &fakeAttachments{}, newFakeRelatedProjects(), &fakeStorage{}, newUUID, clock, viewModes)
}

func TestCreateTaskExplicitViewModeWinsOverTheDefault(t *testing.T) {
	t.Parallel()
	repo := newFakeRepository()
	viewModes := &fakeViewModes{mode: models.AgentViewModeChat}
	useCase := createWithViewModes(repo, viewModes)
	input := newInput("modo terminal")
	input.ViewMode = models.AgentViewModeTerminal

	created, err := useCase.Execute(context.Background(), input)
	require.NoError(t, err)

	assert.Equal(t, models.AgentViewModeTerminal, created.Task.ViewMode)
	stored, err := repo.Find(context.Background(), created.Task.ID)
	require.NoError(t, err)
	require.NotNil(t, stored)
	assert.Equal(t, models.AgentViewModeTerminal, stored.ViewMode)
	assert.Zero(t, viewModes.calls, "the default is not read when the input names a mode")
}

func TestCreateTaskTakesTheDefaultViewModeWhenNoneIsGiven(t *testing.T) {
	t.Parallel()
	repo := newFakeRepository()
	useCase := createWithViewModes(repo, &fakeViewModes{mode: models.AgentViewModeTerminal})

	created, err := useCase.Execute(context.Background(), newInput("usa el default"))
	require.NoError(t, err)

	assert.Equal(t, models.AgentViewModeTerminal, created.Task.ViewMode)
	stored, err := repo.Find(context.Background(), created.Task.ID)
	require.NoError(t, err)
	require.NotNil(t, stored)
	assert.Equal(t, models.AgentViewModeTerminal, stored.ViewMode)
}

func TestCreateTaskFallsBackToChatWhenTheDefaultCannotBeRead(t *testing.T) {
	t.Parallel()
	repo := newFakeRepository()
	useCase := createWithViewModes(repo, &fakeViewModes{err: errors.New("preferences unavailable")})

	created, err := useCase.Execute(context.Background(), newInput("sin preferencia"))
	require.NoError(t, err, "a damaged preference never blocks task creation")

	assert.Equal(t, models.AgentViewModeChat, created.Task.ViewMode)
	assert.Equal(t, models.StatusBacklog, created.Task.Status)
	assert.Equal(t, 1, repo.insertCalls)
}

func TestCreateTaskWithChatDefaultKeepsTheExistingBehaviour(t *testing.T) {
	t.Parallel()
	repo := newFakeRepository()
	starter := &fakeStarter{}
	lifecycle, _ := newLifecycle(repo)
	useCase := application.NewCreateTask(lifecycle, fakeLayout{}, starter, &fakeAttachments{}, newFakeRelatedProjects(), &fakeStorage{}, newUUID, clock, &fakeViewModes{mode: models.AgentViewModeChat})

	created, err := useCase.Execute(context.Background(), newInput("igual que antes"))
	require.NoError(t, err)

	assert.Equal(t, models.AgentViewModeChat, created.Task.ViewMode)
	assert.Equal(t, models.StatusBacklog, created.Task.Status)
	assert.Equal(t, "main", created.Task.BaseBranch)
	assert.Nil(t, created.StartError)
	assert.Empty(t, starter.started)
}
