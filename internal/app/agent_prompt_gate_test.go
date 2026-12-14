package app

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	agentsettingsapp "iworkflow/internal/modules/agent_settings/application"
	agentsettingsmodels "iworkflow/internal/modules/agent_settings/domain/models"
)

// Spec no-default-agent S2: the mode prompt waits until the agent is chosen, or until no agent is installed.

// gateRepository serves one settings row, or fails every read.
type gateRepository struct {
	settings agentsettingsmodels.AgentSettings
	getErr   error
}

func (r *gateRepository) Get(context.Context) (agentsettingsmodels.AgentSettings, error) {
	return r.settings, r.getErr
}

func (r *gateRepository) Save(context.Context, agentsettingsmodels.AgentSettings) error { return nil }

func TestAgentChoiceGateSettlesTheAgentQuestion(t *testing.T) {
	pi := agentsettingsmodels.RuntimePi
	tests := []struct {
		name      string
		settings  agentsettingsmodels.AgentSettings
		getErr    error
		installed []agentsettingsmodels.AgentRuntime
		want      bool
		wantErr   bool
	}{
		{name: "agent chosen: settled", settings: agentsettingsmodels.AgentSettings{Runtime: &pi}, installed: []agentsettingsmodels.AgentRuntime{agentsettingsmodels.RuntimePi}, want: true},
		{name: "agent chosen but uninstalled since: still settled", settings: agentsettingsmodels.AgentSettings{Runtime: &pi}, want: true},
		{name: "no agent chosen, agents installed: the mode prompt waits", installed: []agentsettingsmodels.AgentRuntime{agentsettingsmodels.RuntimePi}, want: false},
		{name: "no agent chosen, none installed: settled, nothing to ask", want: true},
		{name: "the read fails: not settled, with the error", getErr: errors.New("locked"), installed: []agentsettingsmodels.AgentRuntime{agentsettingsmodels.RuntimePi}, want: false, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gate := &agentChoiceGate{}
			gate.bind(
				agentsettingsapp.NewIsAgentChosen(&gateRepository{settings: tc.settings, getErr: tc.getErr}),
				listRuntimesWith(tc.installed...),
			)

			got, err := gate.AgentQuestionSettled(context.Background())

			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.want, got)
		})
	}
}
