package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// fakeNodePrograms answers what the node said about its agent programs, or the error the probe met.
type fakeNodePrograms struct {
	set   outbound.NodeProgramSet
	err   error
	asked []string
}

func (f *fakeNodePrograms) Programs(_ context.Context, nodeID string) (outbound.NodeProgramSet, error) {
	f.asked = append(f.asked, nodeID)
	return f.set, f.err
}

// readyPrograms is a node that has Claude Code, the program every remote start in the tests runs.
type readyPrograms struct{}

func (readyPrograms) Programs(context.Context, string) (outbound.NodeProgramSet, error) {
	return outbound.NodeProgramSet{Known: true, Available: []string{"claude"}}, nil
}

// programAgents is an agent port that names the node program of each runtime in its map. A runtime that is not in it cannot
// run on a node.
type programAgents map[string]string

func (p programAgents) RunsOnNode(runtime models.RuntimeID) bool {
	_, ok := p[runtime.String()]
	return ok
}

func (p programAgents) NodeProgram(runtime models.RuntimeID) (string, bool) {
	program, ok := p[runtime.String()]
	return program, ok
}

// agentOf chooses the runtime of the task.
func agentOf(t *testing.T, runtime string) models.TaskAgentOptions {
	t.Helper()
	id, err := models.ParseRuntimeID(runtime)
	require.NoError(t, err)
	return models.TaskAgentOptions{Runtime: &id}
}

// nodeTask is a backlog terminal task of claude on the node node-ana.
func nodeTask(t *testing.T, runtime string) (*startFixture, models.Task) {
	t.Helper()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	task.ViewMode = models.AgentViewModeTerminal
	task.Agent = agentOf(t, runtime)
	return newStartFixture(task), task
}

// assertNothingCreated is the state a refused start must leave: no claim, no worktree, no agent, and the task in backlog.
func assertNothingCreated(t *testing.T, fx *startFixture, task models.Task) {
	t.Helper()
	assert.Zero(t, fx.repo.claims, "the start is refused before the claim")
	assert.Empty(t, fx.worktrees.created, "no worktree is created on the node")
	assert.Empty(t, fx.runtime.started, "no agent is launched")
	assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
}

// A node that answers its programs and lacks the agent refuses the start before the claim: the task stays in backlog with
// nothing created, and the refusal names the missing agent.
func TestStartTaskRefusesClaudeBeforeTheClaimWhenTheNodeLacksIt(t *testing.T) {
	t.Parallel()
	fx, task := nodeTask(t, "claude")
	programs := &fakeNodePrograms{set: outbound.NodeProgramSet{Known: true}}
	useCase := startOver(fx, fx.runtime, fx.runtime)
	useCase.SetNodePrograms(programs)

	_, err := useCase.Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, errors.NodeProgramMissing("claude"))
	assert.Equal(t, []string{"node-ana"}, programs.asked, "the node is asked about its programs for this task")
	assertNothingCreated(t, fx, task)
}

// A node that has the agent is started as before: the probe only refuses what the node cannot run.
func TestStartTaskStartsClaudeWhenTheNodeHasIt(t *testing.T) {
	t.Parallel()
	fx, task := nodeTask(t, "claude")
	useCase := startOver(fx, fx.runtime, fx.runtime)
	useCase.SetNodePrograms(&fakeNodePrograms{set: outbound.NodeProgramSet{Known: true, Available: []string{"claude"}}})

	_, err := useCase.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, 1, fx.repo.claims)
}

// A node that predates the capability route is trusted for Claude Code only, the one agent such nodes ever ran.
func TestStartTaskKeepsClaudeOnANodeThatPredatesTheRoute(t *testing.T) {
	t.Parallel()
	fx, task := nodeTask(t, "claude")
	useCase := startOver(fx, fx.runtime, fx.runtime)
	useCase.SetNodePrograms(&fakeNodePrograms{set: outbound.NodeProgramSet{Known: false}})

	_, err := useCase.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Equal(t, 1, fx.repo.claims)
}

// Any other agent fails closed on a node that predates the route: its programs are unknown, so it is refused before the claim.
func TestStartTaskRefusesAnAgentOnANodeThatPredatesTheRoute(t *testing.T) {
	t.Parallel()
	fx, task := nodeTask(t, "pi")
	useCase := startOver(fx, fx.runtime, programAgents{"pi": "pi"})
	useCase.SetNodePrograms(&fakeNodePrograms{set: outbound.NodeProgramSet{Known: false}})

	_, err := useCase.Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, errors.NodeProgramsUnknown())
	assertNothingCreated(t, fx, task)
}

// A node that cannot be reached refuses the start with the typed not-ready error, before the claim.
func TestStartTaskRefusesWhenTheNodeCannotBeAsked(t *testing.T) {
	t.Parallel()
	fx, task := nodeTask(t, "claude")
	useCase := startOver(fx, fx.runtime, fx.runtime)
	useCase.SetNodePrograms(&fakeNodePrograms{err: errors.ErrNodeNotReady})

	_, err := useCase.Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, errors.ErrNodeNotReady)
	assertNothingCreated(t, fx, task)
}

// The probe is part of the composition: a remote task is refused before the claim when it is not wired, so the start fails
// loudly instead of starting on a node whose programs are unknown.
func TestStartTaskRefusesARemoteTaskWhenTheNodeProgramsAreNotWired(t *testing.T) {
	t.Parallel()
	fx, task := nodeTask(t, "claude")
	useCase := startOver(fx, fx.runtime, fx.runtime)

	_, err := useCase.Execute(context.Background(), task.ID)

	require.ErrorContains(t, err, "NodePrograms")
	assertNothingCreated(t, fx, task)
}
