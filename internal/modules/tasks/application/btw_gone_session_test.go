package application_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// goneSessionAnswer makes the first fork report that the stored session is gone, and the next one answer. before runs
// once, before the first fork reports, so a test can change the stored session the way the agent would.
func goneSessionAnswer(port *btwRuntimeFake, before func()) func(context.Context, func(models.BtwEvent)) error {
	return func(_ context.Context, sink func(models.BtwEvent)) error {
		if len(port.asked()) == 1 {
			if before != nil {
				before()
			}
			return werrors.ErrBtwSessionGone
		}
		sink(models.NewBtwDelta("ok"))
		sink(models.NewBtwDone(1))
		return nil
	}
}

// setStoredSession replaces the session stored for the task, as the agent would through the store.
func setStoredSession(sessions *agentSessionsFake, id models.TaskID, sessionID string) {
	sessions.mu.Lock()
	defer sessions.mu.Unlock()
	sessions.ids[id] = sessionID
}

// The stored session changed while the gone one was being retried: the fallback clears only the gone id, so the retry
// forks the session the agent reported meanwhile, and the stored id stays.
func TestBtwGoneSessionFallbackKeepsTheSessionReportedMeanwhile(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	port := &btwRuntimeFake{}
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = "s-gone"
	btw := newBtwWithSessions(t, task, port, sessions)
	port.ask = goneSessionAnswer(port, func() { setStoredSession(sessions, task.ID, "s-new") })

	_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

	require.NoError(t, err)
	thread := awaitIdle(t, btw, task.ID)
	calls := port.asked()
	require.Len(t, calls, 2)
	assert.Equal(t, "s-new", calls[1].sessionID, "the retry forks the session the agent reported")
	stored, found := sessions.session(task.ID)
	assert.True(t, found)
	assert.Equal(t, "s-new", stored)
	require.Len(t, thread.Turns, 1)
	assert.Equal(t, models.BtwTurnDone, thread.Turns[0].Status)
}

// A pending mark stored meanwhile (a «Sesión nueva» is under way) refuses the retry: no fork runs over the mark, and the
// question fails.
func TestBtwGoneSessionFallbackNeverForksOverAPendingMark(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	port := &btwRuntimeFake{}
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = "s-gone"
	btw := newBtwWithSessions(t, task, port, sessions)
	// The empty id is the pending mark of a session that is starting.
	port.ask = goneSessionAnswer(port, func() { setStoredSession(sessions, task.ID, "") })

	_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

	require.NoError(t, err)
	thread := awaitIdle(t, btw, task.ID)
	assert.Len(t, port.asked(), 1, "no retry runs over a pending session")
	require.Len(t, thread.Turns, 1)
	assert.Equal(t, models.BtwTurnFailed, thread.Turns[0].Status)
	stored, found := sessions.session(task.ID)
	assert.True(t, found)
	assert.Empty(t, stored, "the pending mark is left as it is")
}

// The fallback is logged, so a stored session that claude lost shows in the log.
// It replaces the process logger, so it must not run in parallel.
func TestBtwGoneSessionFallbackIsLogged(t *testing.T) {
	capture := &warningCapture{}
	previous := slog.Default()
	slog.SetDefault(slog.New(capture))
	t.Cleanup(func() { slog.SetDefault(previous) })
	task := newTask(models.StatusRunning)
	port := &btwRuntimeFake{}
	sessions := newAgentSessionsFake()
	sessions.ids[task.ID] = "s-gone"
	btw := newBtwWithSessions(t, task, port, sessions)
	port.ask = goneSessionAnswer(port, nil)

	_, err := btw.Ask(context.Background(), task.ID, "¿Qué?")

	require.NoError(t, err)
	awaitIdle(t, btw, task.ID)
	capture.mu.Lock()
	defer capture.mu.Unlock()
	logged := false
	for _, message := range capture.messages {
		logged = logged || strings.Contains(message, "gone")
	}
	assert.True(t, logged, "the fallback is logged, got %q", capture.messages)
}
