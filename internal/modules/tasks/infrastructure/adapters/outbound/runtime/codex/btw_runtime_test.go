//go:build unix

package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// The btw runner forks the chat thread in the fake app-server (tests/fixtures/fake_codex_app_server.py), which keeps its
// threads in the state folder. The chat and the fork share that folder, so a fork finds the thread the chat opened.

// fakeArgs are the arguments that run the fake app-server with a state folder and a request log.
func fakeArgs(t *testing.T, state string, requestLog string) []string {
	t.Helper()
	return []string{"-u", fixtureScript(t, "fake_codex_app_server.py"), "--state=" + state, "--log=" + requestLog}
}

// fakeChatIn returns the chat adapter over the fake app-server with the given state folder.
func fakeChatIn(t *testing.T, state string, threadsDir string, requestLog string) *AppServerRuntimeAdapter {
	t.Helper()
	adapter := NewAppServerRuntimeAdapterWithCommand("python3", fakeArgs(t, state, requestLog), threadsDir).WithStopTimeout(testStopTimeout)
	t.Cleanup(func() { adapter.StopAll(context.Background()) })
	return adapter
}

// btwSink keeps the events of one answer. Ask is synchronous, so no lock is needed.
type btwSink struct {
	events []models.BtwEvent
}

func (s *btwSink) add(event models.BtwEvent) {
	s.events = append(s.events, event)
}

// answer is the text the deltas of the answer carry.
func (s *btwSink) answer() string {
	var text strings.Builder
	for _, event := range s.events {
		if event.Kind == models.BtwDelta {
			text.WriteString(event.Text)
		}
	}
	return text.String()
}

// last is the final event, or the zero event when there is none.
func (s *btwSink) last() models.BtwEvent {
	if len(s.events) == 0 {
		return models.BtwEvent{}
	}
	return s.events[len(s.events)-1]
}

// loggedRequests parses the requests the fake received, one per line; a missing log has none.
func loggedRequests(t *testing.T, requestLog string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(requestLog)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	var requests []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var request map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &request))
		requests = append(requests, request)
	}
	return requests
}

// questionOf builds a btw question, failing the test when the text is not one.
func questionOf(t *testing.T, text string) models.BtwQuestion {
	t.Helper()
	question, err := models.NewBtwQuestion(text)
	require.NoError(t, err)
	return question
}

// chatWithThread starts a chat task in cwd and returns its thread id, so there is a session to fork.
func chatWithThread(t *testing.T, chat *AppServerRuntimeAdapter, cwd string) (models.TaskID, string) {
	t.Helper()
	taskID := newTaskID(t)
	sink := newCollectingSink()
	require.NoError(t, chat.Start(context.Background(), taskID, cwd, false, models.LaunchOptions{}, sink))
	session := sink.waitFor(t, isSessionChanged).(models.AgentSessionChanged)
	return taskID, session.SessionRef
}

// A question is answered on a fork of the chat thread: the fork is requested ephemeral, read-only and with approvals asked,
// the answer streams, and the chat thread gets no turn of its own.
func TestBtwAnswersOnAForkOfTheChatThread(t *testing.T) {
	state, threadsDir, requestLog := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "requests.log")
	cwd := t.TempDir()
	chat := fakeChatIn(t, state, threadsDir, requestLog)
	_, mainThread := chatWithThread(t, chat, cwd)

	btw := NewBtwRuntimeAdapterWithCommand("python3", fakeArgs(t, state, requestLog))
	sink := &btwSink{}
	require.NoError(t, btw.Ask(context.Background(), newTaskID(t), cwd, mainThread, questionOf(t, "eco hola"), sink.add))

	assert.Equal(t, "eco: hola", sink.answer())
	assert.Equal(t, models.NewBtwDone(0), sink.last())

	var fork map[string]any
	for _, request := range loggedRequests(t, requestLog) {
		if request["method"] == "thread/fork" {
			fork, _ = request["params"].(map[string]any)
		}
		if request["method"] == "turn/start" {
			params, _ := request["params"].(map[string]any)
			assert.NotEqual(t, mainThread, params["threadId"], "the question never runs on the chat thread")
		}
	}
	require.NotNil(t, fork, "the answer is asked on a fork")
	assert.Equal(t, mainThread, fork["threadId"])
	assert.Equal(t, true, fork["ephemeral"])
	assert.Equal(t, "read-only", fork["sandbox"])
	assert.Equal(t, "untrusted", fork["approvalPolicy"])
}

// Without a session there is nothing to fork: the runner refuses before it starts any process.
func TestBtwWithoutASessionIsNotRunnable(t *testing.T) {
	requestLog := filepath.Join(t.TempDir(), "requests.log")
	btw := NewBtwRuntimeAdapterWithCommand("python3", fakeArgs(t, t.TempDir(), requestLog))
	sink := &btwSink{}

	err := btw.Ask(context.Background(), newTaskID(t), t.TempDir(), "", questionOf(t, "hola"), sink.add)

	assert.ErrorIs(t, err, werrors.ErrBtwNotRunnable)
	assert.Empty(t, sink.events)
	assert.Empty(t, loggedRequests(t, requestLog), "no fork process was started")
}

// A session codex no longer has is reported as gone, with no event, so the caller can forget it.
func TestBtwOfAGoneSessionIsReportedAsGone(t *testing.T) {
	requestLog := filepath.Join(t.TempDir(), "requests.log")
	btw := NewBtwRuntimeAdapterWithCommand("python3", fakeArgs(t, t.TempDir(), requestLog))
	sink := &btwSink{}

	err := btw.Ask(context.Background(), newTaskID(t), t.TempDir(), "thr-unknown", questionOf(t, "hola"), sink.add)

	assert.ErrorIs(t, err, werrors.ErrBtwSessionGone)
	assert.Empty(t, sink.events)
}

// A command the fork asks for is declined, never run: the answer says so and the file is not written.
func TestBtwDeclinesACommandAndRunsNothing(t *testing.T) {
	state, threadsDir, requestLog := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "requests.log")
	cwd := t.TempDir()
	chat := fakeChatIn(t, state, threadsDir, requestLog)
	_, mainThread := chatWithThread(t, chat, cwd)

	btw := NewBtwRuntimeAdapterWithCommand("python3", fakeArgs(t, state, requestLog))
	sink := &btwSink{}
	require.NoError(t, btw.Ask(context.Background(), newTaskID(t), cwd, mainThread, questionOf(t, "APROBAR"), sink.add))

	assert.Equal(t, "fin: decline", sink.answer())
	assert.Equal(t, models.NewBtwDone(0), sink.last())
	assert.NoFileExists(t, filepath.Join(cwd, "aprobado.txt"), "the declined command did not run")
	var declined bool
	for _, request := range loggedRequests(t, requestLog) {
		if result, ok := request["result"].(map[string]any); ok && result["decision"] == "decline" {
			declined = true
		}
	}
	assert.True(t, declined, "the approval was answered with a decline")
}

// A failed turn is a failed answer with its message.
func TestBtwFailedTurnIsAFailedAnswer(t *testing.T) {
	state, threadsDir, requestLog := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "requests.log")
	cwd := t.TempDir()
	chat := fakeChatIn(t, state, threadsDir, requestLog)
	_, mainThread := chatWithThread(t, chat, cwd)

	btw := NewBtwRuntimeAdapterWithCommand("python3", fakeArgs(t, state, requestLog))
	sink := &btwSink{}
	require.NoError(t, btw.Ask(context.Background(), newTaskID(t), cwd, mainThread, questionOf(t, "FALLA"), sink.add))

	assert.Equal(t, models.NewBtwFailed("fallo simulado"), sink.last())
}

// Cancelling the context stops the fork: the answer ends as cancelled and the call returns.
func TestBtwCancelStopsTheFork(t *testing.T) {
	state, threadsDir, requestLog := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "requests.log")
	cwd := t.TempDir()
	chat := fakeChatIn(t, state, threadsDir, requestLog)
	_, mainThread := chatWithThread(t, chat, cwd)

	btw := NewBtwRuntimeAdapterWithCommand("python3", fakeArgs(t, state, requestLog))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sink := &btwSink{}
	done := make(chan error, 1)
	go func() { done <- btw.Ask(ctx, newTaskID(t), cwd, mainThread, questionOf(t, "HANG"), sink.add) }()

	require.Eventually(t, func() bool {
		for _, request := range loggedRequests(t, requestLog) {
			if request["method"] == "turn/start" {
				return true
			}
		}
		return false
	}, testWait, 20*time.Millisecond, "the fork started its turn")
	cancel()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(testWait):
		t.Fatal("the cancelled answer did not return")
	}
	assert.Equal(t, models.NewBtwFailed("cancelled"), sink.last())
}
