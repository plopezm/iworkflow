//nolint:wrapcheck // Port errors are returned unwrapped, as the other use cases of the package return them.
package application

import (
	"context"
	"log/slog"
	"sync"
	"time"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

const (
	// pendingSession is the stored session of a task whose agent is starting and has not reported its session yet. The
	// btw questions never fork it: they are refused until the agent reports, so neither a stored id nor the latest
	// session of the folder (which may be the one just replaced) answers them.
	pendingSession = ""
	// sessionStoreAttempts is how many times the session the agent reported is written before it is kept for the next event.
	sessionStoreAttempts = 3
	// sessionStoreBackoff is the pause before the first retry of a session write; each later pause doubles.
	sessionStoreBackoff = 100 * time.Millisecond
)

// markSessionPending stores that the agent of the task is starting without a session yet. A nil store keeps nothing.
func markSessionPending(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID, at time.Time) error {
	if sessions == nil {
		return nil
	}
	return sessions.Set(ctx, id, pendingSession, at)
}

// forgetSession drops the stored session of a task that ended (reset, discarded). A failure is logged, not returned: an
// ended task cannot be asked, and the next launch marks its session pending before any question can fork it.
func forgetSession(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID) {
	if sessions == nil {
		return
	}
	if err := sessions.Clear(ctx, id); err != nil {
		slog.Warn("could not forget the agent session of a task that ended", "task_id", id.String(), "error", err)
	}
}

// storeSession writes the session the agent reported. A write that fails is tried again after a pause that doubles,
// up to sessionStoreAttempts writes, because the protocol reports a session only when it changes and would not send it
// again. The error of the last write is returned when none succeeds.
func storeSession(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID, sessionID string, at time.Time) error {
	backoff := sessionStoreBackoff
	for attempt := 1; ; attempt++ {
		err := sessions.Set(ctx, id, sessionID, at)
		if err == nil || attempt >= sessionStoreAttempts {
			return err
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return err
		case <-timer.C:
		}
		backoff *= 2
	}
}

// sessionBook holds the session of each task whose write failed for good, so the next event of the task writes it again.
// A markPending or a forget ends the held session for good, so a replaced session is never written back. Each task has
// its own lock, held for the whole of a write, so the writes and drops of one task are ordered while a task whose store
// is slow or down holds up only its own events. It lives on the shared task lifecycle.
type sessionBook struct {
	// mu guards held and locks. It is held only for the map accesses, never while the store is called.
	mu    sync.Mutex
	held  map[models.TaskID]string
	locks map[models.TaskID]*taskSessionLock
}

// taskSessionLock is the lock of one task. users counts its holders and waiters, so the entry goes with the last of them.
type taskSessionLock struct {
	mu    sync.Mutex
	users int
}

// lockTask takes the session lock of the task and returns the function that releases it.
func (b *sessionBook) lockTask(id models.TaskID) func() {
	b.mu.Lock()
	if b.locks == nil {
		b.locks = make(map[models.TaskID]*taskSessionLock)
	}
	lock, ok := b.locks[id]
	if !ok {
		lock = &taskSessionLock{}
		b.locks[id] = lock
	}
	lock.users++
	b.mu.Unlock()

	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		b.mu.Lock()
		defer b.mu.Unlock()
		lock.users--
		if lock.users == 0 {
			delete(b.locks, id)
		}
	}
}

// heldSession returns the session held for the task, and false when none is held.
func (b *sessionBook) heldSession(id models.TaskID) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sessionID, held := b.held[id]
	return sessionID, held
}

// hold keeps the session of the task for the next event, which writes it again.
func (b *sessionBook) hold(id models.TaskID, sessionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.held == nil {
		b.held = make(map[models.TaskID]string)
	}
	b.held[id] = sessionID
}

// release drops the session held for the task.
func (b *sessionBook) release(id models.TaskID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.held, id)
}

// store writes the session the agent reported and holds it when the write fails for good.
func (b *sessionBook) store(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID, sessionID string, at time.Time) error {
	unlock := b.lockTask(id)
	defer unlock()
	err := storeSession(ctx, sessions, id, sessionID, at)
	if err == nil {
		b.release(id)
		return nil
	}
	b.hold(id, sessionID)
	return err
}

// replay writes again the held session of the task, if any, with one attempt. It runs before each event of the task, so
// a session is not lost to a store that was down for a moment; a store that keeps failing is tried once per event, and
// the event goes on without any wait.
func (b *sessionBook) replay(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID, at time.Time) {
	if _, held := b.heldSession(id); !held || sessions == nil {
		return
	}
	unlock := b.lockTask(id)
	defer unlock()
	sessionID, held := b.heldSession(id)
	if !held {
		return
	}
	if err := sessions.Set(ctx, id, sessionID, at); err != nil {
		slog.Warn("could not store the agent session", "task_id", id.String(), "error", err)
		return
	}
	b.release(id)
}

// markPending marks the agent of the task as starting without a session, and drops the held session once the mark is stored.
func (b *sessionBook) markPending(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID, at time.Time) error {
	unlock := b.lockTask(id)
	defer unlock()
	if err := markSessionPending(ctx, sessions, id, at); err != nil {
		return err
	}
	b.release(id)
	return nil
}

// forget drops the stored session of a task that ended, and the session held for it.
func (b *sessionBook) forget(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID) {
	unlock := b.lockTask(id)
	defer unlock()
	b.release(id)
	forgetSession(ctx, sessions, id)
}

// afterGone is the fallback of a fork whose stored session claude no longer has (gone). Under the task's lock it clears
// the stored id only while it still is the gone one, then reads the store again: the session the store holds now is the
// one to fork. A pending mark refuses the question, since no fork may run over it. Without a stored session the fork
// continues the latest session of the folder, as a task that never reported one does.
func (b *sessionBook) afterGone(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID, gone string) (string, error) {
	if sessions == nil {
		return "", nil
	}
	unlock := b.lockTask(id)
	defer unlock()
	current, found, err := sessions.Find(ctx, id)
	if err != nil {
		return "", err
	}
	if found && current == gone {
		if err := sessions.Clear(ctx, id); err != nil {
			return "", err
		}
	}
	current, found, err = sessions.Find(ctx, id)
	if err != nil {
		return "", err
	}
	if !found {
		return "", nil
	}
	if current == pendingSession {
		return "", werrors.ErrBtwNotRunnable
	}
	return current, nil
}
