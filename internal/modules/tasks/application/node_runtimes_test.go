package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// The task form offers, for a chosen node, only the agents the node can run: the same answer a start gives, so the form
// never offers what the start would refuse.
func TestNodeRuntimesKeepsOnlyTheAgentsTheNodeCanRun(t *testing.T) {
	t.Parallel()
	runtimes := application.NewNodeRuntimes(programAgents{"claude": "claude", "pi": "pi"},
		&fakeNodePrograms{set: outbound.NodeProgramSet{Known: true, Available: []string{"claude"}}})

	kept, err := runtimes.Filter(context.Background(), "node-ana", []string{"pi", "cursor", "claude"})

	require.NoError(t, err)
	assert.Equal(t, []string{"claude"}, kept, "pi has no program on the node, cursor cannot run on one, claude is there")
}

// A node that predates the capability route offers Claude Code alone, as a start there would accept it.
func TestNodeRuntimesOffersClaudeOnANodeThatPredatesTheRoute(t *testing.T) {
	t.Parallel()
	runtimes := application.NewNodeRuntimes(programAgents{"claude": "claude", "pi": "pi"},
		&fakeNodePrograms{set: outbound.NodeProgramSet{Known: false}})

	kept, err := runtimes.Filter(context.Background(), "node-ana", []string{"pi", "claude"})

	require.NoError(t, err)
	assert.Equal(t, []string{"claude"}, kept)
}

// A node that cannot be asked offers nothing and says why: the form shows no agent for it instead of guessing.
func TestNodeRuntimesFailsWhenTheNodeCannotBeAsked(t *testing.T) {
	t.Parallel()
	runtimes := application.NewNodeRuntimes(programAgents{"claude": "claude"},
		&fakeNodePrograms{err: werrors.ErrNodeNotReady})

	kept, err := runtimes.Filter(context.Background(), "node-ana", []string{"claude"})

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Empty(t, kept)
}

// The node is asked only when some agent can run on a node at all, and not once per agent.
func TestNodeRuntimesAsksTheNodeOnlyForAgentsThatRunOnNodes(t *testing.T) {
	t.Parallel()
	programs := &fakeNodePrograms{set: outbound.NodeProgramSet{Known: true, Available: []string{"claude"}}}
	runtimes := application.NewNodeRuntimes(programAgents{"claude": "claude"}, programs)

	_, err := runtimes.Filter(context.Background(), "node-ana", []string{"pi", "cursor"})
	require.NoError(t, err)
	assert.Empty(t, programs.asked, "no agent of the list runs on a node: the node is not asked")

	_, err = runtimes.Filter(context.Background(), "node-ana", []string{"claude", "claude"})
	require.NoError(t, err)
	assert.Equal(t, []string{"node-ana"}, programs.asked, "the node is asked once for the whole list")
}
