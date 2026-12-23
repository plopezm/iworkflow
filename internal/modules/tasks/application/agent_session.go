//nolint:wrapcheck // Port errors are returned unwrapped, as the other use cases of the package return them.
package application

import (
	"context"
	"log/slog"
	"sync"
	"time"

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
// A markPending or a forget ends the held session for good, so a replaced session is never written back. Writes and drops
// share one lock, so a replay never lands after the drop that followed it. It lives on the shared task lifecycle.
type sessionBook struct {
	mu   sync.Mutex
	held map[models.TaskID]string
}

// store writes the session the agent reported and holds it when the write fails for good.
func (b *sessionBook) store(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID, sessionID string, at time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.write(ctx, sessions, id, sessionID, at)
}

// replay writes again the held session of the task, if any. It runs before each event of the task, so a session is not
// lost to a store that was down for a moment.
func (b *sessionBook) replay(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID, at time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sessionID, held := b.held[id]
	if !held || sessions == nil {
		return
	}
	if err := b.write(ctx, sessions, id, sessionID, at); err != nil {
		slog.Warn("could not store the agent session", "task_id", id.String(), "error", err)
	}
}

// markPending marks the agent of the task as starting without a session, and drops the held session once the mark is stored.
func (b *sessionBook) markPending(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID, at time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := markSessionPending(ctx, sessions, id, at); err != nil {
		return err
	}
	delete(b.held, id)
	return nil
}

// forget drops the stored session of a task that ended, and the session held for it.
func (b *sessionBook) forget(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.held, id)
	forgetSession(ctx, sessions, id)
}

// write stores the session and holds it when the write fails for good. The caller holds the lock.
func (b *sessionBook) write(ctx context.Context, sessions outbound.TaskAgentSessions, id models.TaskID, sessionID string, at time.Time) error {
	err := storeSession(ctx, sessions, id, sessionID, at)
	if err == nil {
		delete(b.held, id)
		return nil
	}
	if b.held == nil {
		b.held = make(map[models.TaskID]string)
	}
	b.held[id] = sessionID
	return err
}
