//go:build unix

package codex

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// The adapter runs the fake app-server (tests/fixtures/fake_codex_app_server.py) as a real subprocess. The fake follows
// the protocol of codex-cli 0.180.0; it never calls a model.

const (
	testWait        = 10 * time.Second
	testStopTimeout = 500 * time.Millisecond
)

// collectingSink records the events of one run and wakes the waiters on each arrival.
type collectingSink struct {
	mu     sync.Mutex
	events []models.AgentEvent
	notify chan struct{}
}

func newCollectingSink() *collectingSink {
	return &collectingSink{notify: make(chan struct{}, 1)}
}

func (s *collectingSink) Handle(_ context.Context, _ models.TaskID, event models.AgentEvent) {
	s.mu.Lock()
	s.events = append(s.events, event)
	s.mu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default:
	}
}

func (s *collectingSink) snapshot() []models.AgentEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

// waitFor blocks until an event matches predicate and returns the first match.
func (s *collectingSink) waitFor(t *testing.T, predicate func(models.AgentEvent) bool) models.AgentEvent {
	t.Helper()
	deadline := time.After(testWait)
	for {
		for _, event := range s.snapshot() {
			if predicate(event) {
				return event
			}
		}
		select {
		case <-s.notify:
		case <-deadline:
			t.Fatalf("timed out waiting for an event; got %#v", s.snapshot())
		}
	}
}

// fixtureScript returns the path of a fixture under tests/fixtures, relative to the module root.
func fixtureScript(t *testing.T, name string) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			break
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, parent, dir, "go.mod not found above the test package")
		dir = parent
	}
	return filepath.Join(dir, "tests", "fixtures", name)
}

// fakeAdapter returns the adapter over the fake app-server, its threads kept in threadsDir and its requests logged in
// requestLog.
func fakeAdapter(t *testing.T, threadsDir string, requestLog string) *AppServerRuntimeAdapter {
	t.Helper()
	state := t.TempDir()
	adapter := NewAppServerRuntimeAdapterWithCommand("python3", []string{
		"-u", fixtureScript(t, "fake_codex_app_server.py"),
		"--state=" + state, "--log=" + requestLog,
	}, threadsDir).WithStopTimeout(testStopTimeout)
	t.Cleanup(func() { adapter.StopAll(context.Background()) })
	return adapter
}

func newTaskID(t *testing.T) models.TaskID {
	t.Helper()
	taskID, err := models.NewTaskID()
	require.NoError(t, err)
	return taskID
}

// isSessionChanged matches the thread id the agent reports; isMessage matches an assistant message with the text.
func isSessionChanged(event models.AgentEvent) bool {
	_, ok := event.(models.AgentSessionChanged)
	return ok
}

func isMessage(text string) func(models.AgentEvent) bool {
	return func(event models.AgentEvent) bool {
		message, ok := event.(models.AssistantMessage)
		return ok && message.Text == text
	}
}

func isSettled(event models.AgentEvent) bool {
	_, ok := event.(models.RunSettled)
	return ok
}

// A prompt is answered through the thread the agent opened, and the thread id is kept for the task.
func TestChatAnswersAPromptAndKeepsTheThreadOfTheTask(t *testing.T) {
	threadsDir := t.TempDir()
	adapter := fakeAdapter(t, threadsDir, filepath.Join(t.TempDir(), "requests.log"))
	taskID := newTaskID(t)
	sink := newCollectingSink()

	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), false, models.LaunchOptions{}, sink))
	session := sink.waitFor(t, isSessionChanged).(models.AgentSessionChanged)
	require.NotEmpty(t, session.SessionRef)

	require.NoError(t, adapter.Send(context.Background(), taskID, models.PromptCommand{Message: "eco hola"}))
	sink.waitFor(t, isMessage("eco: hola"))
	sink.waitFor(t, isSettled)

	saved, err := os.ReadFile(filepath.Join(threadsDir, taskID.String()))
	require.NoError(t, err)
	assert.Equal(t, session.SessionRef, string(saved))
	assert.True(t, adapter.IsRunning(context.Background(), taskID))
}

// A resume reopens the saved thread with thread/resume, so the same thread answers.
func TestChatResumeReopensTheSavedThread(t *testing.T) {
	threadsDir := t.TempDir()
	requestLog := filepath.Join(t.TempDir(), "requests.log")
	adapter := fakeAdapter(t, threadsDir, requestLog)
	taskID := newTaskID(t)
	first := newCollectingSink()
	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), false, models.LaunchOptions{}, first))
	threadID := first.waitFor(t, isSessionChanged).(models.AgentSessionChanged).SessionRef
	require.NoError(t, adapter.Stop(context.Background(), taskID))

	second := newCollectingSink()
	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), true, models.LaunchOptions{}, second))
	resumed := second.waitFor(t, isSessionChanged).(models.AgentSessionChanged)
	assert.Equal(t, threadID, resumed.SessionRef)

	logged, err := os.ReadFile(requestLog)
	require.NoError(t, err)
	assert.Contains(t, string(logged), `"method": "thread/resume"`)
	assert.Contains(t, string(logged), threadID)
}

// A resume with no saved thread starts a new one, and the adapter keeps nothing when it has no folder for threads.
func TestResumeWithoutASavedThreadStartsANewOne(t *testing.T) {
	adapter := fakeAdapter(t, "", filepath.Join(t.TempDir(), "requests.log"))
	taskID := newTaskID(t)
	sink := newCollectingSink()
	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), true, models.LaunchOptions{}, sink))
	session := sink.waitFor(t, isSessionChanged).(models.AgentSessionChanged)
	assert.NotEmpty(t, session.SessionRef)
	notices := 0
	for _, event := range sink.snapshot() {
		if notice, ok := event.(models.Notice); ok && notice.Level == models.NoticeWarning {
			notices++
			assert.Contains(t, notice.Message, "nueva", "the notice says a new conversation was started")
		}
	}
	assert.Equal(t, 1, notices, "a resume without a readable saved thread says it started a new conversation")
}

// An approval waits for the user and is answered with the decision: a confirmation accepts the command.
func TestApprovalWaitsForTheUserAndAcceptsOnConfirm(t *testing.T) {
	adapter := fakeAdapter(t, t.TempDir(), filepath.Join(t.TempDir(), "requests.log"))
	taskID := newTaskID(t)
	sink := newCollectingSink()
	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), false, models.LaunchOptions{}, sink))
	sink.waitFor(t, isSessionChanged)

	require.NoError(t, adapter.Send(context.Background(), taskID, models.PromptCommand{Message: "APROBAR"}))
	request := sink.waitFor(t, func(event models.AgentEvent) bool {
		_, ok := event.(models.DialogRequested)
		return ok
	}).(models.DialogRequested)
	assert.Equal(t, dialogCommandTitle, request.Request.Title)

	require.NoError(t, adapter.Send(context.Background(), taskID, models.AnswerDialogCommand{
		DialogID: request.Request.ID, Answer: models.ConfirmedAnswer{Confirmed: true},
	}))
	sink.waitFor(t, isMessage("fin: accept"))
	sink.waitFor(t, isSettled)
	assert.Contains(t, toolFinishedOutputs(sink), "decision accept")
}

// A refusal declines the command: the turn carries on and the tool call finishes as an error.
func TestApprovalDeclinedOnRefusal(t *testing.T) {
	adapter := fakeAdapter(t, t.TempDir(), filepath.Join(t.TempDir(), "requests.log"))
	taskID := newTaskID(t)
	sink := newCollectingSink()
	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), false, models.LaunchOptions{}, sink))
	sink.waitFor(t, isSessionChanged)

	require.NoError(t, adapter.Send(context.Background(), taskID, models.PromptCommand{Message: "RECHAZAR"}))
	request := sink.waitFor(t, func(event models.AgentEvent) bool {
		_, ok := event.(models.DialogRequested)
		return ok
	}).(models.DialogRequested)
	require.NoError(t, adapter.Send(context.Background(), taskID, models.AnswerDialogCommand{
		DialogID: request.Request.ID, Answer: models.ConfirmedAnswer{Confirmed: false},
	}))
	sink.waitFor(t, isMessage("fin: decline"))
	sink.waitFor(t, isSettled)
	assert.Contains(t, toolFinishedOutputs(sink), "decision decline")
}

// Abort interrupts the turn that runs and the run settles.
func TestChatAbortInterruptsTheRunningTurn(t *testing.T) {
	adapter := fakeAdapter(t, t.TempDir(), filepath.Join(t.TempDir(), "requests.log"))
	taskID := newTaskID(t)
	sink := newCollectingSink()
	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), false, models.LaunchOptions{}, sink))
	sink.waitFor(t, isSessionChanged)

	require.NoError(t, adapter.Send(context.Background(), taskID, models.PromptCommand{Message: "HANG"}))
	// The turn id is recorded when turn/start is answered, which the fake does before the turn starts: RunStarted means it is known.
	sink.waitFor(t, func(event models.AgentEvent) bool {
		_, ok := event.(models.RunStarted)
		return ok
	})
	require.NoError(t, adapter.Send(context.Background(), taskID, models.AbortCommand{}))
	sink.waitFor(t, isSettled)
}

// A failed turn reports its error and the agent stays usable for the next prompt.
func TestAFailedTurnKeepsTheAgentUsable(t *testing.T) {
	adapter := fakeAdapter(t, t.TempDir(), filepath.Join(t.TempDir(), "requests.log"))
	taskID := newTaskID(t)
	sink := newCollectingSink()
	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), false, models.LaunchOptions{}, sink))
	sink.waitFor(t, isSessionChanged)

	require.NoError(t, adapter.Send(context.Background(), taskID, models.PromptCommand{Message: "FALLA"}))
	sink.waitFor(t, func(event models.AgentEvent) bool {
		notice, ok := event.(models.Notice)
		return ok && notice.Level == models.NoticeError && notice.Message == "fallo simulado"
	})
	sink.waitFor(t, isSettled)

	require.NoError(t, adapter.Send(context.Background(), taskID, models.PromptCommand{Message: "eco ok"}))
	sink.waitFor(t, isMessage("eco: ok"))
	assert.True(t, adapter.IsRunning(context.Background(), taskID))
}

// Stop ends the process and the ProcessExited event reaches the sink before Stop returns.
func TestStopEndsTheProcess(t *testing.T) {
	adapter := fakeAdapter(t, t.TempDir(), filepath.Join(t.TempDir(), "requests.log"))
	taskID := newTaskID(t)
	sink := newCollectingSink()
	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), false, models.LaunchOptions{}, sink))
	sink.waitFor(t, isSessionChanged)

	require.NoError(t, adapter.Stop(context.Background(), taskID))
	assert.False(t, adapter.IsRunning(context.Background(), taskID))
	sink.waitFor(t, func(event models.AgentEvent) bool { _, ok := event.(models.ProcessExited); return ok })
}

// The codex chat declares what it runs: dialogs, model, effort and resume, and not btw, steering, follow-ups or modes.
func TestChatDeclaresOnlyWhatItSupports(t *testing.T) {
	adapter := NewAppServerRuntimeAdapter("codex", t.TempDir())
	want := models.AgentCapabilities{Dialogs: true, ModelSelection: true, ThinkingLevels: true, Resume: true}
	assert.Equal(t, want, adapter.Capabilities(models.TaskID{}))
	assert.Equal(t, want, adapter.RuntimeCapabilities(nil))
	assert.False(t, want.Btw)
}

// toolFinishedOutputs joins the outputs of the finished tool calls, so a test can read what the command reported.
func toolFinishedOutputs(sink *collectingSink) string {
	var outputs []string
	for _, event := range sink.snapshot() {
		if finished, ok := event.(models.ToolFinished); ok {
			outputs = append(outputs, finished.Output)
		}
	}
	return strings.Join(outputs, "\n")
}

// A resume the app-server refuses opens a new thread for this run, but the saved id of the task stays, so a later retry
// can reach the original conversation.
func TestAFailedResumeKeepsTheSavedThreadForALaterRetry(t *testing.T) {
	threadsDir := t.TempDir()
	adapter := fakeAdapter(t, threadsDir, filepath.Join(t.TempDir(), "requests.log"))
	taskID := newTaskID(t)
	const original = "thr-missing"
	require.NoError(t, os.WriteFile(filepath.Join(threadsDir, taskID.String()), []byte(original), 0o644))

	sink := newCollectingSink()
	require.NoError(t, adapter.Start(context.Background(), taskID, t.TempDir(), true, models.LaunchOptions{}, sink))
	session := sink.waitFor(t, isSessionChanged).(models.AgentSessionChanged)
	require.NotEqual(t, original, session.SessionRef, "the refused resume is answered by a new thread")

	saved, err := os.ReadFile(filepath.Join(threadsDir, taskID.String()))
	require.NoError(t, err)
	assert.Equal(t, original, string(saved))
}
