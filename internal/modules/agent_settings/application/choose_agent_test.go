package application_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/application"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
)

// fakeChoice stores the first runtime it receives, as the SQLite statement does, and records every call.
type fakeChoice struct {
	mu     sync.Mutex
	stored *models.AgentRuntime
	calls  []models.AgentRuntime
	err    error
}

func (f *fakeChoice) ChooseRuntimeIfUnset(_ context.Context, runtime models.AgentRuntime) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, runtime)
	if f.err != nil {
		return false, f.err
	}
	if f.stored != nil {
		return false, nil
	}
	f.stored = &runtime
	return true, nil
}

func TestChooseAgentStoresAnInstalledAgentOnlyWhenNoneIsStored(t *testing.T) {
	pi := models.RuntimePi
	tests := []struct {
		name         string
		installed    map[models.AgentRuntime]bool
		alreadyStore *models.AgentRuntime
		raw          string
		wantStored   bool
		wantErr      error
		wantCalls    int
		wantStoredAs *models.AgentRuntime
	}{
		{
			name:         "installed and nothing stored yet: stored",
			installed:    map[models.AgentRuntime]bool{models.RuntimePi: true, models.RuntimeClaude: true},
			raw:          "pi",
			wantStored:   true,
			wantCalls:    1,
			wantStoredAs: &pi,
		},
		{
			name:         "installed but an agent is stored already: the stored one is kept",
			installed:    map[models.AgentRuntime]bool{models.RuntimePi: true, models.RuntimeClaude: true},
			alreadyStore: &pi,
			raw:          "claude",
			wantStored:   false,
			wantCalls:    1,
			wantStoredAs: &pi,
		},
		{
			name:      "not installed: refused without touching storage",
			installed: map[models.AgentRuntime]bool{models.RuntimePi: true},
			raw:       "claude",
			wantErr:   agenterrors.ErrRuntimeNotInstalled,
		},
		{
			name:      "no agent installed at all: refused",
			installed: map[models.AgentRuntime]bool{},
			raw:       "pi",
			wantErr:   agenterrors.ErrRuntimeNotInstalled,
		},
		{
			name:      "unknown identifier: refused before the scan",
			installed: map[models.AgentRuntime]bool{models.RuntimePi: true},
			raw:       "copilot",
			wantErr:   agenterrors.ErrInvalidRuntime,
		},
		{
			name:      "empty identifier: refused, it is not a choice",
			installed: map[models.AgentRuntime]bool{models.RuntimePi: true},
			raw:       "",
			wantErr:   agenterrors.ErrInvalidRuntime,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			choice := &fakeChoice{stored: tc.alreadyStore}
			useCase := application.NewChooseAgent(choice, application.NewListRuntimes(&fakeAvailability{installed: tc.installed}))

			stored, err := useCase.Execute(context.Background(), tc.raw)

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.wantStored, stored)
			assert.Len(t, choice.calls, tc.wantCalls, "storage is touched only for an installed agent")
			if tc.wantStoredAs != nil {
				require.NotNil(t, choice.stored)
				assert.Equal(t, *tc.wantStoredAs, *choice.stored)
			}
		})
	}
}

func TestChooseAgentReturnsTheStorageFailure(t *testing.T) {
	failure := agenterrors.Repository(errors.New("locked"))
	useCase := application.NewChooseAgent(
		&fakeChoice{err: failure},
		application.NewListRuntimes(&fakeAvailability{installed: map[models.AgentRuntime]bool{models.RuntimePi: true}}),
	)

	stored, err := useCase.Execute(context.Background(), "pi")

	require.ErrorIs(t, err, agenterrors.ErrRepository)
	assert.False(t, stored)
}

// Concurrent first answers: each call sees the installed agents, and the port keeps exactly one of them.
func TestChooseAgentConcurrentFirstAnswersKeepExactlyOne(t *testing.T) {
	choice := &fakeChoice{}
	useCase := application.NewChooseAgent(choice, application.NewListRuntimes(&fakeAvailability{installed: map[models.AgentRuntime]bool{
		models.RuntimePi: true, models.RuntimeClaude: true, models.RuntimeCursor: true,
	}}))

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		winners int
	)
	for _, raw := range []string{"pi", "claude", "cursor"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			stored, err := useCase.Execute(context.Background(), raw)
			assert.NoError(t, err)
			if stored {
				mu.Lock()
				winners++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	assert.Equal(t, 1, winners)
	require.NotNil(t, choice.stored)
}

func TestIsAgentChosenReportsWhetherARuntimeIsStored(t *testing.T) {
	pi := models.RuntimePi
	tests := []struct {
		name     string
		settings models.AgentSettings
		getErr   error
		want     bool
		wantErr  bool
	}{
		{name: "nothing stored", settings: models.AgentSettings{}, want: false},
		{name: "a runtime is stored", settings: models.AgentSettings{Runtime: &pi}, want: true},
		{name: "the read fails: not chosen, with the error", getErr: errors.New("locked"), want: false, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			useCase := application.NewIsAgentChosen(&fakeRepository{settings: tc.settings, getErr: tc.getErr})

			got, err := useCase.Execute(context.Background())

			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.want, got)
		})
	}
}
