package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// agentsHidingRuntime is an agent runtime that does not answer the node question: it forwards the agent runtime port and
// nothing else, the way a decorator written over the port would.
type agentsHidingRuntime struct {
	outbound.AgentRuntime
}

// startOver builds the start use case over the given runtime, with the same collaborators as the fixture's start. The node
// agents are wired only when given: a nil agents leaves the port unwired, as a composition without it does.
func startOver(fx *startFixture, runtime outbound.AgentRuntime, agents outbound.NodeAgents) *application.StartTask {
	related := application.NewPrepareRelatedLaunch(application.NewListTaskRelatedProjects(fx.related, relatedWorkspaces()), fx.probe)
	useCase := application.NewStartTask(fx.lifecycle, fx.worktrees, runtime, fx.settings, &resumeSink{}, fx.attachments, fx.storage, related, fixedUUID(uuid.New()), clock)
	useCase.SetRemoteWorktrees(readyRemotes{})
	useCase.SetNodeTransfer(&nodeBundler{}, &nodeTransfer{})
	if agents != nil {
		useCase.SetNodeAgents(agents)
	}
	return useCase
}

// A remote TUI task starts on its node when the runtime does not answer the node question itself: the capability comes from
// the explicit wiring, not from a type assertion on the runtime that a decorator can hide.
func TestStartTaskRunsARemoteTaskWhenItsRuntimeHidesTheNodeCapability(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	task.ViewMode = models.AgentViewModeTerminal
	task.Agent = claudeAgent(t)
	fx := newStartFixture(task)
	useCase := startOver(fx, agentsHidingRuntime{AgentRuntime: fx.runtime}, fx.runtime)
	useCase.SetNodePrograms(readyPrograms{})

	_, err := useCase.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, 1, fx.repo.claims)
	require.Len(t, fx.runtime.started, 1)
	assert.Equal(t, "node-ana", fx.runtime.started[0].node, "the launch runs on the node of the task")
}

// A remote task is refused before the claim when the composition did not wire the node agents, even though the runtime could
// answer: the start fails loudly instead of refusing every node task as if no agent ran on a node.
func TestStartTaskRefusesARemoteTaskWhenTheNodeAgentsAreNotWired(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	task.ViewMode = models.AgentViewModeTerminal
	task.Agent = claudeAgent(t)
	fx := newStartFixture(task)
	useCase := startOver(fx, fx.runtime, nil)

	_, err := useCase.Execute(context.Background(), task.ID)

	require.ErrorContains(t, err, "puerto NodeAgents")
	assert.Zero(t, fx.repo.claims, "a remote task is never claimed without the node agents")
	assert.Empty(t, fx.worktrees.created)
	assert.Empty(t, fx.runtime.started)
	assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
}
