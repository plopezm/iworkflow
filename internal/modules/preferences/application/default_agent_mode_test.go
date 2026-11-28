package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/preferences/application"
	domainerrors "iworkflow/internal/modules/preferences/domain/errors"
	"iworkflow/internal/modules/preferences/domain/models"
)

func TestGetDefaultAgentModeIsChatUntilChosen(t *testing.T) {
	mode, err := application.NewGetDefaultAgentMode(newFakeRepository()).Execute(context.Background())
	require.NoError(t, err)
	assert.Equal(t, models.DefaultAgentModeChat, mode)
}

func TestSaveDefaultAgentModeStoresTerminalAndBlankRestoresChat(t *testing.T) {
	repository := newFakeRepository()
	save := application.NewSaveDefaultAgentMode(repository)
	mode, err := save.Execute(context.Background(), " Terminal ")
	require.NoError(t, err)
	assert.Equal(t, models.DefaultAgentModeTerminal, mode)
	assert.Equal(t, models.DefaultAgentModeTerminal, repository.agentMode)
	_, err = save.Execute(context.Background(), "")
	require.NoError(t, err)
	assert.Equal(t, models.DefaultAgentModeChat, repository.agentMode)
}

func TestSaveDefaultAgentModeRejectsUnknownValueWithoutWriting(t *testing.T) {
	repository := newFakeRepository()
	_, err := application.NewSaveDefaultAgentMode(repository).Execute(context.Background(), "tui")
	var invalid *domainerrors.InvalidAgentModeError
	require.ErrorAs(t, err, &invalid)
	assert.Zero(t, repository.writes)
}

func TestSaveDefaultAgentModeReportsStorageFailures(t *testing.T) {
	repository := newFakeRepository()
	repository.writeErr = errStorage
	_, err := application.NewSaveDefaultAgentMode(repository).Execute(context.Background(), "terminal")
	require.ErrorIs(t, err, errStorage)
}

func TestDefaultAgentModeIsNotChosenUntilAModeIsStored(t *testing.T) {
	repository := newFakeRepository()
	chosen, err := application.NewIsDefaultAgentModeChosen(repository).Execute(context.Background())
	require.NoError(t, err)
	assert.False(t, chosen)

	_, err = application.NewSaveDefaultAgentMode(repository).Execute(context.Background(), "chat")
	require.NoError(t, err)
	chosen, err = application.NewIsDefaultAgentModeChosen(repository).Execute(context.Background())
	require.NoError(t, err)
	assert.True(t, chosen)
}

func TestIsDefaultAgentModeChosenReportsReadFailuresAsNotChosen(t *testing.T) {
	repository := newFakeRepository()
	repository.readErr = errStorage

	chosen, err := application.NewIsDefaultAgentModeChosen(repository).Execute(context.Background())

	require.Error(t, err)
	assert.False(t, chosen)
}
