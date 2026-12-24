package application_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
)

// agentSessionsFake is the store of the claude session of each task. Each failure is set by the test: setErr fails
// every write, setFailures fails that many writes and then succeeds. recordedAfter holds the runtime calls recorded at
// the first write (Set or Clear), through snapshot.
type agentSessionsFake struct {
	mu            sync.Mutex
	ids           map[models.TaskID]string
	setErr        error
	setFailures   int
	findErr       error
	clearErr      error
	snapshot      func() []string
	recordedAfter []string
	recorded      bool
}

func newAgentSessionsFake() *agentSessionsFake {
	return &agentSessionsFake{ids: map[models.TaskID]string{}}
}

// record keeps the runtime calls seen at this write, when the test asked for them.
func (s *agentSessionsFake) record() {
	if s.snapshot == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.recorded {
		s.recordedAfter, s.recorded = s.snapshot(), true
	}
}

func (s *agentSessionsFake) Set(_ context.Context, id models.TaskID, sessionID string, _ time.Time) error {
	s.record()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.setErr != nil {
		return s.setErr
	}
	if s.setFailures > 0 {
		s.setFailures--
		return errors.New("database is locked")
	}
	s.ids[id] = sessionID
	return nil
}

func (s *agentSessionsFake) Find(_ context.Context, id models.TaskID) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.findErr != nil {
		return "", false, s.findErr
	}
	sessionID, ok := s.ids[id]
	return sessionID, ok, nil
}

func (s *agentSessionsFake) Clear(_ context.Context, id models.TaskID) error {
	s.record()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.clearErr != nil {
		return s.clearErr
	}
	delete(s.ids, id)
	return nil
}

// session returns the stored session of the task, and false when there is none.
func (s *agentSessionsFake) session(id models.TaskID) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sessionID, ok := s.ids[id]
	return sessionID, ok
}

// A session the agent reports is stored for its task and is not part of the history of the task.
func TestAgentSessionChangedIsStoredForTheTaskAndNeverRecorded(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	repo := newFakeRepository(task)
	lifecycle, _ := newLifecycle(repo)
	sessions := newAgentSessionsFake()
	handle := application.NewHandleAgentEvent(lifecycle, clock)
	handle.SetAgentSessions(sessions)

	require.NoError(t, handle.Execute(context.Background(), task.ID, models.AgentSessionChanged{SessionRef: "s-1"}))

	sessionID, ok := sessions.session(task.ID)
	assert.True(t, ok)
	assert.Equal(t, "s-1", sessionID)
	assert.Empty(t, repo.events, "the session is not an event of the task")
}

// A session the agent reports later replaces the one stored: the fork resumes the current session.
func TestAgentSessionChangedReplacesTheStoredOne(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	sessions := newAgentSessionsFake()
	handle := application.NewHandleAgentEvent(lifecycle, clock)
	handle.SetAgentSessions(sessions)

	require.NoError(t, handle.Execute(context.Background(), task.ID, models.AgentSessionChanged{SessionRef: "s-1"}))
	require.NoError(t, handle.Execute(context.Background(), task.ID, models.AgentSessionChanged{SessionRef: "s-2"}))

	sessionID, _ := sessions.session(task.ID)
	assert.Equal(t, "s-2", sessionID)
}

// A store that fails for good makes the event fail, so the receiver logs it.
func TestAgentSessionChangedReportsAStoreFailure(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	sessions := newAgentSessionsFake()
	sessions.setErr = errors.New("disk full")
	handle := application.NewHandleAgentEvent(lifecycle, clock)
	handle.SetAgentSessions(sessions)

	err := handle.Execute(context.Background(), task.ID, models.AgentSessionChanged{SessionRef: "s-1"})

	require.Error(t, err)
}

// The protocol reports a session once, when it changes, so a write that fails must be tried again: one failed write
// does not lose the session the agent reported.
func TestAgentSessionChangedIsRetriedWhenTheStoreFailsOnce(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	sessions := newAgentSessionsFake()
	sessions.setFailures = 1
	handle := application.NewHandleAgentEvent(lifecycle, clock)
	handle.SetAgentSessions(sessions)

	require.NoError(t, handle.Execute(context.Background(), task.ID, models.AgentSessionChanged{SessionRef: "s-1"}))

	sessionID, ok := sessions.session(task.ID)
	assert.True(t, ok)
	assert.Equal(t, "s-1", sessionID)
}

// When every attempt of the write fails, the session is not forgotten: the next event of the task writes it again.
func TestAgentSessionChangedIsWrittenByTheNextEventWhenEveryAttemptFails(t *testing.T) {
	t.Parallel()
	task := newTask(models.StatusRunning)
	lifecycle, _ := newLifecycle(newFakeRepository(task))
	sessions := newAgentSessionsFake()
	sessions.setFailures = 3
	handle := application.NewHandleAgentEvent(lifecycle, clock)
	handle.SetAgentSessions(sessions)

	require.Error(t, handle.Execute(context.Background(), task.ID, models.AgentSessionChanged{SessionRef: "s-1"}))
	require.NoError(t, handle.Execute(context.Background(), task.ID, models.TextDelta{Delta: "hola"}))

	sessionID, ok := sessions.session(task.ID)
	assert.True(t, ok)
	assert.Equal(t, "s-1", sessionID)
}
