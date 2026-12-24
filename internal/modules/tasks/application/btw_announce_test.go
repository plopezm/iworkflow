package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// A stored btw question is announced on the task stream twice: when it is stored and when its answer ends. Each notice is
// the btw kind only, so the open lists of the task refresh, and the main conversation gets no event of its own.
func TestBtwAnnouncesAStoredQuestionAndItsEnd(t *testing.T) {
	task := newTask(models.StatusIdle)
	repo := newFakeRepository(task)
	lifecycle, publisher := newLifecycle(repo)
	port := &btwRuntimeFake{ask: func(_ context.Context, sink func(models.BtwEvent)) error {
		sink(models.NewBtwDelta("respuesta"))
		sink(models.NewBtwDone(7))
		return nil
	}}
	btw := application.NewBtw(lifecycle, btwAgentRuntimeFake{btw: true}, port, newBtwStoreFake(), clock, btwUUIDs)
	t.Cleanup(btw.Close)

	_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")
	require.NoError(t, err)
	awaitIdle(t, btw, task.ID)

	require.Len(t, publisher.published, 2, "one notice when the question is stored, one when its answer ends")
	for _, event := range publisher.published {
		assert.Equal(t, task.ID, event.TaskID)
		assert.IsType(t, models.BtwQuestionsChangedEventKind{}, event.Kind)
		assert.False(t, event.Kind.IsPersistent(), "a notice is not stored in the history")
	}
}
