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

// fixedMode answers whether the default agent mode is chosen.
type fixedMode struct {
	chosen bool
	err    error
}

func (m fixedMode) Execute(context.Context) (bool, error) { return m.chosen, m.err }

// The search dialog comes after the agent and the mode: it waits while either is open, and reports a failed read as not
// settled, so the dialog keeps waiting.
func TestSearchConsentGateWaitsForTheAgentAndTheMode(t *testing.T) {
	pi := agentsettingsmodels.RuntimePi
	chosen := &gateRepository{settings: agentsettingsmodels.AgentSettings{Runtime: &pi}}
	open := &gateRepository{}

	tests := []struct {
		name    string
		agent   *gateRepository
		agents  []agentsettingsmodels.AgentRuntime
		mode    fixedMode
		want    bool
		wantErr bool
	}{
		{name: "agent and mode settled", agent: chosen, mode: fixedMode{chosen: true}, want: true},
		{name: "agent question open: waits even with the mode chosen", agent: open, agents: []agentsettingsmodels.AgentRuntime{agentsettingsmodels.RuntimePi}, mode: fixedMode{chosen: true}, want: false},
		{name: "mode not chosen: waits", agent: chosen, mode: fixedMode{chosen: false}, want: false},
		{name: "mode read fails: not settled, with the error", agent: chosen, mode: fixedMode{err: errors.New("locked")}, want: false, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agent := &agentChoiceGate{}
			agent.bind(agentsettingsapp.NewIsAgentChosen(tc.agent), listRuntimesWith(tc.agents...))
			gate := &searchConsentGate{mode: tc.mode, agent: agent}

			got, err := gate.EarlierQuestionsSettled(context.Background())

			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.want, got)
		})
	}
}
