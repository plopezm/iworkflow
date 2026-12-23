package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// A task that runs on an irelay node has its worktree on the node. A btw fork would run on this PC in that path, so the
// question is refused before anything forks or is stored.
func TestBtwAskOnANodeTaskForksAndStoresNothing(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusIdle)
	task.NodeID = "node-1"
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	port := &btwRuntimeFake{}
	store := newBtwStoreFake()
	btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: true}, port, store, clock, btwUUIDs)
	t.Cleanup(btw.Close)

	thread, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

	require.ErrorIs(t, err, werrors.NodeBtwUnsupported())
	assert.Empty(t, thread.Turns)
	assert.Empty(t, port.asked(), "the fork must not run on this PC")
	_, ok := btw.Snapshot(task.ID)
	assert.False(t, ok, "no thread must be created")
	stored, err := store.ListByTask(context.Background(), task.ID)
	require.NoError(t, err)
	assert.Empty(t, stored, "the question must not be stored")
}
