package application_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// A fork that returns after its answer ended must not touch the turn of the next question.
func TestBtwAFinishedForkDoesNotEndTheNextTurn(t *testing.T) {
	var calls atomic.Int32
	release, left, second := make(chan struct{}), make(chan struct{}), make(chan struct{})
	fx := newBtwFixture(t, newTask(models.StatusIdle), true, func(_ context.Context, sink func(models.BtwEvent)) error {
		if calls.Add(1) == 1 {
			defer close(left)
			sink(models.NewBtwDelta("first"))
			sink(models.NewBtwDone(1))
			<-release
			return nil
		}
		<-second
		return nil
	})
	defer close(second)
	_, err := fx.btw.Ask(context.Background(), fx.task.ID, "one")
	require.NoError(t, err)
	awaitIdle(t, fx.btw, fx.task.ID)
	_, err = fx.btw.Ask(context.Background(), fx.task.ID, "two")
	require.NoError(t, err)

	close(release)
	<-left

	assert.Never(t, func() bool { _, live := fx.btw.Live(fx.task.ID); return !live }, 50*time.Millisecond, time.Millisecond, "the second turn is still being written")
}

// Until the answer is stored the task stays busy, so no follow-up reads a history that lacks it.
func TestBtwStaysBusyUntilTheAnswerIsStored(t *testing.T) {
	store := newBtwStoreFake()
	storing, stored := make(chan struct{}), make(chan struct{})
	var once sync.Once
	store.beforeFinish = func() { once.Do(func() { close(storing) }); <-stored }
	fx := newBtwStoredFixture(t, newTask(models.StatusIdle), store, answerOK("first"))
	first, err := fx.btw.Ask(context.Background(), fx.task.ID, "one")
	require.NoError(t, err)
	<-storing

	_, err = fx.btw.FollowUp(context.Background(), fx.task.ID, first.ConversationID, "two")

	assert.ErrorIs(t, err, werrors.ErrBtwBusy)
	close(stored)
	awaitIdle(t, fx.btw, fx.task.ID)
}

// An answer that could not be stored is still the context of its follow-ups.
func TestBtwFollowUpCarriesAnAnswerTheStoreRefused(t *testing.T) {
	store := newBtwStoreFake()
	store.finishFailures = 1000
	fx := newBtwStoredFixture(t, newTask(models.StatusIdle), store, answerOK("kept"))
	first, err := fx.btw.Ask(context.Background(), fx.task.ID, "one")
	require.NoError(t, err)
	awaitIdle(t, fx.btw, fx.task.ID)

	_, err = fx.btw.FollowUp(context.Background(), fx.task.ID, first.ConversationID, "two")

	require.NoError(t, err)
	awaitAsks(t, fx.port, 2)
	assert.Equal(t, historyPrompt([][2]string{{"one", "kept"}}, "two"), fx.port.asked()[1].prompt)
}
