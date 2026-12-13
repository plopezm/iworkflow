package application_test

import (
	"context"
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
		{"default installed", installedSet{models.RuntimeGentleShell: true, models.RuntimePi: true}, nil, models.RuntimeGentleShell, nil},
		{"default missing falls back to pi", installedSet{models.RuntimePi: true}, nil, models.RuntimePi, nil},
		{"explicit installed is kept", installedSet{models.RuntimeGentleShell: true, models.RuntimeClaude: true}, ptr(models.RuntimeClaude), models.RuntimeClaude, nil},
		{"explicit uninstalled falls back silently", installedSet{models.RuntimePi: true, models.RuntimeClaude: true}, ptr(models.RuntimeCursor), models.RuntimePi, nil},
		{"fallback follows selector order", installedSet{models.RuntimeAgy: true, models.RuntimeClaude: true}, nil, models.RuntimeClaude, nil},
		{"none installed", installedSet{}, nil, "", agenterrors.ErrNoRuntimeInstalled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := application.NewResolveRuntime(application.NewListRuntimes(tt.installed)).Execute(context.Background(), tt.requested)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.Contains(t, err.Error(), "IWF_GENTLE_SHELL_BIN")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
