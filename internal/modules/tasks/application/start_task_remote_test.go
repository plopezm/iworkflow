package application_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// startRemotes records the nodes a start resolves. Scope A has no remote host yet, so every node is refused.
type startRemotes struct {
	resolved []string
}

func (r *startRemotes) ForNode(nodeID string) (outbound.Worktree, error) {
	r.resolved = append(r.resolved, nodeID)
	return nil, werrors.ErrNodeNotReady
}

// A remote task is refused by its node host before the claim: no local worktree is created, nothing is claimed and
// the task stays in backlog.
func TestStartTaskRefusesARemoteTaskThroughItsHostBeforeClaiming(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	task.NodeID = "node-ana"
	fx := newStartFixture(task)
	remotes := &startRemotes{}
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetRemoteWorktrees(remotes)

	_, err := useCase.Execute(context.Background(), task.ID)

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Equal(t, []string{"node-ana"}, remotes.resolved)
	assert.Zero(t, fx.repo.claims, "a remote task is never claimed on this PC")
	assert.Empty(t, fx.worktrees.created, "the local worktree is never created for a remote task")
	assert.Equal(t, models.StatusBacklog, fx.repo.tasks[task.ID].Status)
}

// A local task never asks a remote host and starts with its worktree on this PC.
func TestStartTaskNeverAsksARemoteHostForALocalTask(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusBacklog)
	fx := newStartFixture(task)
	remotes := &startRemotes{}
	useCase := fx.start(fixedUUID(uuid.New()))
	useCase.SetRemoteWorktrees(remotes)

	_, err := useCase.Execute(context.Background(), task.ID)

	require.NoError(t, err)
	assert.Empty(t, remotes.resolved)
	assert.NotEmpty(t, fx.worktrees.created)
}
