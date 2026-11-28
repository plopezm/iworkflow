package app

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	prefsapp "iworkflow/internal/modules/preferences/application"
	prefsmodels "iworkflow/internal/modules/preferences/domain/models"
	prefsoutbound "iworkflow/internal/modules/preferences/domain/ports/outbound"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
)

// fakeDefaultModeRepository answers only the default agent mode; the other methods are never called.
type fakeDefaultModeRepository struct {
	prefsoutbound.PreferencesRepository
	mode prefsmodels.DefaultAgentMode
	err  error
}

func (f *fakeDefaultModeRepository) DefaultAgentMode(_ context.Context) (prefsmodels.DefaultAgentMode, error) {
	return f.mode, f.err
}

func newViewModeBridge(repository *fakeDefaultModeRepository) *taskViewModeBridge {
	return newTaskViewModeBridge(prefsapp.NewGetDefaultAgentMode(repository))
}

func TestTaskViewModeBridgeMapsTheTerminalPreference(t *testing.T) {
	t.Parallel()
	bridge := newViewModeBridge(&fakeDefaultModeRepository{mode: prefsmodels.DefaultAgentModeTerminal})

	mode, err := bridge.Default(context.Background())
	require.NoError(t, err)
	assert.Equal(t, tasksmodels.AgentViewModeTerminal, mode)
}

func TestTaskViewModeBridgeMapsTheChatPreference(t *testing.T) {
	t.Parallel()
	bridge := newViewModeBridge(&fakeDefaultModeRepository{mode: prefsmodels.DefaultAgentModeChat})

	mode, err := bridge.Default(context.Background())
	require.NoError(t, err)
	assert.Equal(t, tasksmodels.AgentViewModeChat, mode)
}

func TestTaskViewModeBridgeTreatsAnUnknownStoredModeAsChat(t *testing.T) {
	t.Parallel()
	bridge := newViewModeBridge(&fakeDefaultModeRepository{mode: prefsmodels.DefaultAgentMode("tmux")})

	mode, err := bridge.Default(context.Background())
	require.NoError(t, err)
	assert.Equal(t, tasksmodels.AgentViewModeChat, mode)
}

func TestTaskViewModeBridgeReportsAReadFailure(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("preferences unavailable")
	bridge := newViewModeBridge(&fakeDefaultModeRepository{err: sentinel})

	mode, err := bridge.Default(context.Background())
	require.ErrorIs(t, err, sentinel)
	assert.Equal(t, tasksmodels.AgentViewModeChat, mode, "the failure comes with chat, the safe default")
}
