package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// btwLaunchRuntimeFake answers the capability of the runtime a pinned task names, and whether the launch recorded for a
// task that names none has a btw adapter.
type btwLaunchRuntimeFake struct {
	outbound.AgentRuntime
	pinned   bool
	launched bool
}

func (r btwLaunchRuntimeFake) RuntimeCapabilities(*models.RuntimeID) models.AgentCapabilities {
	capabilities := models.MinimalAgentCapabilities()
	capabilities.Btw = r.pinned
	return capabilities
}

func (r btwLaunchRuntimeFake) BtwAvailable(models.TaskID) bool {
	return r.launched
}

// A task that names no runtime is answered by the btw adapter of the launch it recorded. A runtime that names none
// does not decide by its capability: its launch does.
func TestBtwOfATaskThatNamesNoRuntimeFollowsItsLaunch(t *testing.T) {
	t.Run("the launch has a btw adapter: the question is forked and stored", func(t *testing.T) {
		task := newTask(models.StatusIdle)
		lifecycle, _ := newLifecycle(newFakeRepository(task))
		port := &btwRuntimeFake{}
		store := newBtwStoreFake()
		btw := application.NewBtw(lifecycle, btwLaunchRuntimeFake{launched: true}, port, store, clock, btwUUIDs)
		t.Cleanup(btw.Close)

		_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

		require.NoError(t, err)
		awaitAsks(t, port, 1)
		assert.Len(t, store.all(), 1)
	})

	t.Run("the launch has no btw adapter: refused before anything is forked or stored", func(t *testing.T) {
		task := newTask(models.StatusIdle)
		lifecycle, _ := newLifecycle(newFakeRepository(task))
		port := &btwRuntimeFake{}
		store := newBtwStoreFake()
		btw := application.NewBtw(lifecycle, btwLaunchRuntimeFake{pinned: true, launched: false}, port, store, clock, btwUUIDs)
		t.Cleanup(btw.Close)

		_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

		assert.ErrorIs(t, err, werrors.ErrBtwUnsupported)
		assert.Empty(t, port.asked())
		assert.Empty(t, store.all())
	})
}

// A pinned runtime keeps its capability as the answer, whatever the recorded launch says.
func TestBtwOfAPinnedRuntimeKeepsItsCapability(t *testing.T) {
	pi, err := models.ParseRuntimeID("pi")
	require.NoError(t, err)

	t.Run("capable runtime: answered even without a recorded launch", func(t *testing.T) {
		task := newTask(models.StatusIdle)
		task.Agent.Runtime = &pi
		lifecycle, _ := newLifecycle(newFakeRepository(task))
		port := &btwRuntimeFake{}
		btw := application.NewBtw(lifecycle, btwLaunchRuntimeFake{pinned: true, launched: false}, port, newBtwStoreFake(), clock, btwUUIDs)
		t.Cleanup(btw.Close)

		_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

		require.NoError(t, err)
		awaitAsks(t, port, 1)
	})

	t.Run("runtime without btw: refused even with a recorded launch", func(t *testing.T) {
		task := newTask(models.StatusIdle)
		task.Agent.Runtime = &pi
		lifecycle, _ := newLifecycle(newFakeRepository(task))
		port := &btwRuntimeFake{}
		btw := application.NewBtw(lifecycle, btwLaunchRuntimeFake{pinned: false, launched: true}, port, newBtwStoreFake(), clock, btwUUIDs)
		t.Cleanup(btw.Close)

		_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

		assert.ErrorIs(t, err, werrors.ErrBtwUnsupported)
		assert.Empty(t, port.asked())
	})
}
