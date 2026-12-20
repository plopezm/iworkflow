package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// Resuming a TUI task that runs on an irelay node continues its agent on that node, with --continue and no folder of this
// PC, so the session returns to the node that holds the task.
func TestResumeTaskContinuesTheAgentOnItsNode(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusInterrupted)
	task.NodeID = "node-ana"
	task.ViewMode = models.AgentViewModeTerminal
	fx := newResumeFixture(task)

	err := fx.resumeTask().Execute(context.Background(), task.ID)

	require.NoError(t, err)
	require.Len(t, fx.runtime.started, 1)
	assert.Equal(t, "node-ana", fx.runtime.started[0].node)
	assert.True(t, fx.runtime.started[0].resume)
	assert.Empty(t, fx.runtime.started[0].options.AddDirs)
}

// PRESERVE: resuming a local task starts it on this PC, with no node in its context.
func TestResumeTaskOfALocalTaskCarriesNoNode(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusInterrupted)
	task.ViewMode = models.AgentViewModeTerminal
	fx := newResumeFixture(task)

	require.NoError(t, fx.resumeTask().Execute(context.Background(), task.ID))

	require.Len(t, fx.runtime.started, 1)
	assert.Empty(t, fx.runtime.started[0].node)
}

// The folder of a node task lives on its node, so resuming it checks the worktree there and never on this PC.
func TestResumeTaskChecksTheWorktreeOnItsNode(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusInterrupted)
	task.NodeID = "node-ana"
	task.ViewMode = models.AgentViewModeTerminal
	fx := newResumeFixture(task)

	require.NoError(t, fx.resumeTask().Execute(context.Background(), task.ID))

	assert.Equal(t, []string{"node-ana"}, fx.worktrees.existsNodes, "the worktree is checked on the node")
}
