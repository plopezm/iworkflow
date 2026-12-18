package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/application"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
)

type installedSet map[models.AgentRuntime]bool

func (s installedSet) Installed(_ context.Context, runtime models.AgentRuntime) bool {
	return s[runtime]
}

func ptr(runtime models.AgentRuntime) *models.AgentRuntime { return &runtime }

func TestResolveRuntime(t *testing.T) {
	tests := []struct {
		name      string
		installed installedSet
		requested *models.AgentRuntime
		want      models.AgentRuntime
		wantErr   error
	}{
		{"no agent chosen is an error even when agents are installed", installedSet{models.RuntimeGentleShell: true, models.RuntimePi: true}, nil, "", agenterrors.ErrNoAgentChosen},
		{"no agent chosen and none installed reports the missing choice", installedSet{}, nil, "", agenterrors.ErrNoAgentChosen},
		{"explicit installed is kept", installedSet{models.RuntimeGentleShell: true, models.RuntimeClaude: true}, ptr(models.RuntimeClaude), models.RuntimeClaude, nil},
		{"explicit uninstalled falls back silently", installedSet{models.RuntimePi: true, models.RuntimeClaude: true}, ptr(models.RuntimeCursor), models.RuntimePi, nil},
		{"fallback of a chosen agent follows selector order", installedSet{models.RuntimeAgy: true, models.RuntimeClaude: true}, ptr(models.RuntimeCursor), models.RuntimeClaude, nil},
		{"chosen agent with none installed", installedSet{}, ptr(models.RuntimePi), "", agenterrors.ErrNoRuntimeInstalled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := application.NewResolveRuntime(application.NewListRuntimes(tt.installed)).Execute(context.Background(), tt.requested)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				if errors.Is(tt.wantErr, agenterrors.ErrNoRuntimeInstalled) {
					assert.Contains(t, err.Error(), "IWF_GENTLE_SHELL_BIN")
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// undeterminedSet is an availability whose probe of some runtimes could not finish.
type undeterminedSet struct {
	installedSet
	unknown map[models.AgentRuntime]bool
}

func (s undeterminedSet) Undetermined(_ context.Context, runtime models.AgentRuntime) bool {
	return s.unknown[runtime]
}

func TestResolveRuntimeKeepsTheConfiguredAgentWhenItsProbeCouldNotFinish(t *testing.T) {
	availability := undeterminedSet{
		installedSet: installedSet{models.RuntimePi: true},
		unknown:      map[models.AgentRuntime]bool{models.RuntimeClaude: true},
	}
	resolve := application.NewResolveRuntime(application.NewListRuntimes(availability))

	got, err := resolve.Execute(context.Background(), ptr(models.RuntimeClaude))
	require.NoError(t, err)
	assert.Equal(t, models.RuntimeClaude, got, "an unfinished probe does not replace the configured agent")

	got, err = resolve.Execute(context.Background(), ptr(models.RuntimeCursor))
	require.NoError(t, err)
	assert.Equal(t, models.RuntimePi, got, "a definitive absence still falls back")
}
