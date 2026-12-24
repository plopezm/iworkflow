package di

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// runtimeWithoutNodeAgents is an agent runtime that hides the node capability: it forwards the runtime port and nothing else.
type runtimeWithoutNodeAgents struct {
	outbound.AgentRuntime
}

// The composition wires the node agents from the runtime it builds. A runtime that does not implement them fails the
// composition at construction, instead of every remote start being refused later as an unsupported agent.
func TestRequireNodeAgentsFailsLoudlyForARuntimeWithoutTheCapability(t *testing.T) {
	t.Parallel()
	router, err := newAgentRuntime(RuntimeBinaries{}, nil, nil, nil, "", "")
	require.NoError(t, err)

	agents, err := requireNodeAgents(router)
	require.NoError(t, err)
	assert.NotNil(t, agents)

	hidden, err := requireNodeAgents(runtimeWithoutNodeAgents{AgentRuntime: router})
	require.ErrorContains(t, err, "NodeAgents")
	assert.Nil(t, hidden)
}
