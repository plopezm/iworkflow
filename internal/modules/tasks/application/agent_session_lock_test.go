package application_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// gatedSessions holds the first write of one task until the gate opens. entered is told when that write starts, so a
// test knows the write is blocked before it starts the event of another task.
type gatedSessions struct {
	*agentSessionsFake
	gated   models.TaskID
	entered chan struct{}
	gate    chan struct{}
}

var _ outbound.TaskAgentSessions = (*gatedSessions)(nil)

func (g *gatedSessions) Set(ctx context.Context, id models.TaskID, sessionID string, at time.Time) error {
	if id == g.gated {
		g.entered <- struct{}{}
		<-g.gate
	}
	return g.agentSessionsFake.Set(ctx, id, sessionID, at)
}

// A write that waits on the store for one task does not hold up the session of another task: the lock is per task.
func TestBlockedSessionWriteOfOneTaskDoesNotHoldUpAnother(t *testing.T) {
	t.Parallel()
	a := newTask(models.StatusRunning)
	b := newTask(models.StatusRunning)
	fx := newResumeFixture(a, b)
	gate := make(chan struct{})
	var openOnce sync.Once
	openGate := func() { openOnce.Do(func() { close(gate) }) }
	t.Cleanup(openGate)
	sessions := &gatedSessions{agentSessionsFake: newAgentSessionsFake(), gated: a.ID, entered: make(chan struct{}, 1), gate: gate}
	handle := application.NewHandleAgentEvent(fx.lifecycle, clock)
	handle.SetAgentSessions(sessions)

	aDone := make(chan error, 1)
	go func() {
		aDone <- handle.Execute(context.Background(), a.ID, models.AgentSessionChanged{SessionRef: "s-a"})
	}()
	select {
	case <-sessions.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the write of the first task never started")
	}

	bDone := make(chan error, 1)
	go func() {
		bDone <- handle.Execute(context.Background(), b.ID, models.AgentSessionChanged{SessionRef: "s-b"})
	}()
	select {
	case err := <-bDone:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("the event of another task waits for the blocked write: the session lock must be per task")
	}
	sessionID, ok := sessions.session(b.ID)
	assert.True(t, ok)
	assert.Equal(t, "s-b", sessionID)

	openGate()
	require.NoError(t, <-aDone)
}

// A held session is written once per event while the store keeps failing: the replay makes a single attempt, so the
// events of the task are not stalled by retries and sleeps.
func TestHeldSessionIsWrittenOncePerEventWhileTheStoreFails(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	fx := newResumeFixture(task)
	sessions := newAgentSessionsFake()
	sessions.setFailures = 3
	handle := application.NewHandleAgentEvent(fx.lifecycle, clock)
	handle.SetAgentSessions(sessions)
	require.Error(t, handle.Execute(context.Background(), task.ID, models.AgentSessionChanged{SessionRef: "s-old"}), "three attempts fail and the session is held")

	sessions.mu.Lock()
	sessions.setFailures = 100
	sessions.mu.Unlock()
	require.NoError(t, handle.Execute(context.Background(), task.ID, models.TextDelta{Delta: "a"}))
	require.NoError(t, handle.Execute(context.Background(), task.ID, models.TextDelta{Delta: "b"}))

	sessions.mu.Lock()
	attempts := 100 - sessions.setFailures
	sessions.mu.Unlock()
	assert.Equal(t, 2, attempts, "one write attempt per event, no retry loop")
}
