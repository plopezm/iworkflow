package inbound

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// btwForkDouble is the btw port of the tests. It streams one delta when answer is set, waits for release when it is
// set (or for the cancel of the fork), then ends with err, or with a clean end when err is nil.
type btwForkDouble struct {
	answer  string
	release chan struct{}
	err     error
}

func (f *btwForkDouble) Ask(ctx context.Context, _ models.TaskID, _ string, _ string, _ models.BtwQuestion, sink func(models.BtwEvent)) error {
	if f.answer != "" {
		sink(models.NewBtwDelta(f.answer))
	}
	if f.release != nil {
		select {
		case <-f.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if f.err != nil {
		return f.err
	}
	sink(models.NewBtwDone(0))
	return nil
}

// btwAgentDouble is the main agent runtime as the btw use case sees it. Only the capabilities answer; Send and Start
// are counted, so a test can prove the btw routes never reach the main conversation. Any other method panics, because
// the embedded interface is nil.
type btwAgentDouble struct {
	outbound.AgentRuntime
	btw    bool
	sends  atomic.Int32
	starts atomic.Int32
}

func (a *btwAgentDouble) RuntimeCapabilities(*models.RuntimeID) models.AgentCapabilities {
	return models.AgentCapabilities{Btw: a.btw}
}

func (a *btwAgentDouble) Send(context.Context, models.TaskID, models.AgentCommand) error {
	a.sends.Add(1)
	return nil
}

func (a *btwAgentDouble) Start(context.Context, models.TaskID, string, bool, models.LaunchOptions, inbound.AgentEventSink) error {
	a.starts.Add(1)
	return nil
}

// btwTaskRepoDouble holds the one task the tests act on. Without it every task is unknown.
type btwTaskRepoDouble struct {
	outbound.TaskRepository
	task *models.Task
}

func (r *btwTaskRepoDouble) Find(_ context.Context, id models.TaskID) (*models.Task, error) {
	if r.task == nil || r.task.ID.String() != id.String() {
		return nil, nil
	}
	found := *r.task
	return &found, nil
}

// btwHarness mounts the btw handlers over the real use case, with the doubles above.
type btwHarness struct {
	btw    *application.Btw
	fork   *btwForkDouble
	agent  *btwAgentDouble
	router chi.Router
}

// runningBtwTask is a task that has a worktree and was started, so it has a session to fork.
func runningBtwTask(t *testing.T) *models.Task {
	t.Helper()
	claude, err := models.ParseRuntimeID("claude")
	require.NoError(t, err)
	return &models.Task{
		ID:           taskID(t),
		Title:        "Task under btw",
		Status:       models.StatusRunning,
		WorktreePath: t.TempDir(),
		Agent:        models.TaskAgentOptions{Runtime: &claude},
	}
}

// btwStoreDouble is the question store of the btw use case in these tests: it keeps the rows in memory.
type btwStoreDouble struct {
	mu   sync.Mutex
	rows []models.StoredBtwQuestion
}

func (s *btwStoreDouble) Add(_ context.Context, question models.StoredBtwQuestion) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows = append(s.rows, question)
	return nil
}

func (s *btwStoreDouble) Finish(_ context.Context, id string, status models.BtwTurnStatus, answer string, errText string, endedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		if s.rows[i].ID == id && s.rows[i].Status == models.BtwTurnStreaming {
			s.rows[i].Status, s.rows[i].Answer, s.rows[i].Error, s.rows[i].EndedAt = status, answer, errText, &endedAt
		}
	}
	return nil
}

func (s *btwStoreDouble) ListByTask(_ context.Context, taskID models.TaskID) ([]models.StoredBtwQuestion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var listed []models.StoredBtwQuestion
	for _, row := range s.rows {
		if row.TaskID == taskID {
			listed = append([]models.StoredBtwQuestion{row}, listed...)
		}
	}
	return listed, nil
}

func (s *btwStoreDouble) ListByConversation(_ context.Context, taskID models.TaskID, conversationID string) ([]models.StoredBtwQuestion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var turns []models.StoredBtwQuestion
	for _, row := range s.rows {
		if row.TaskID == taskID && row.ConversationID == conversationID {
			turns = append(turns, row)
		}
	}
	return turns, nil
}

func (s *btwStoreDouble) Find(_ context.Context, id string) (*models.StoredBtwQuestion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		if s.rows[i].ID == id {
			found := s.rows[i]
			return &found, nil
		}
	}
	return nil, nil
}

func (s *btwStoreDouble) DeleteByTask(_ context.Context, taskID models.TaskID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var kept []models.StoredBtwQuestion
	for _, row := range s.rows {
		if row.TaskID != taskID {
			kept = append(kept, row)
		}
	}
	s.rows = kept
	return nil
}

func (s *btwStoreDouble) FailStreaming(_ context.Context, message string, endedAt time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	failed := 0
	for i := range s.rows {
		if s.rows[i].Status == models.BtwTurnStreaming {
			s.rows[i].Status, s.rows[i].Error, s.rows[i].EndedAt = models.BtwTurnFailed, message, &endedAt
			failed++
		}
	}
	return failed, nil
}

func newBtwHarness(t *testing.T, fork *btwForkDouble, btwCapable bool, task *models.Task) *btwHarness {
	t.Helper()
	agent := &btwAgentDouble{btw: btwCapable}
	lifecycle := application.NewTaskLifecycle(&btwTaskRepoDouble{task: task}, btwPublisherDouble{}, nil, application.Clock(time.Now))
	btw := application.NewBtw(lifecycle, agent, fork, &btwStoreDouble{}, application.Clock(time.Now), application.UUIDGenerator(uuid.NewRandom))
	t.Cleanup(btw.Close)
	handlers := NewBtwHandlers(btw)
	router := chi.NewRouter()
	handlers.Mount(router)
	return &btwHarness{btw: btw, fork: fork, agent: agent, router: router}
}

// serve sends one request to the btw routes in English, so the texts of the answers are the English ones.
func (h *btwHarness) serve(method string, target string, form url.Values) *httptest.ResponseRecorder {
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	request := httptest.NewRequest(method, target, body)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("HX-Request", "true")
	request = inEnglish(request)
	recorder := httptest.NewRecorder()
	h.router.ServeHTTP(recorder, request)
	return recorder
}

func btwTarget(t *testing.T) string {
	return "/tasks/" + taskID(t).String() + "/btw"
}

func btwQuestion(text string) url.Values {
	return url.Values{"message": {text}}
}

// threadTurns is the number of turns the use case stores for the task.
func threadTurns(h *btwHarness, t *testing.T) int {
	t.Helper()
	conversations, err := h.btw.Conversations(context.Background(), taskID(t))
	require.NoError(t, err)
	count := 0
	for _, conversation := range conversations {
		count += len(conversation.Turns)
	}
	return count
}

// A question asked from the composer answers the link of its tab, which the page opens: no thread goes to the chat.
func TestBtwPostAnswersWithTheLinkOfTheQuestionTab(t *testing.T) {
	t.Parallel()
	fork := &btwForkDouble{answer: "Half done", release: make(chan struct{})}
	h := newBtwHarness(t, fork, true, runningBtwTask(t))
	t.Cleanup(func() { close(fork.release) })

	recorder := h.serve(http.MethodPost, btwTarget(t), btwQuestion("What is left?"))

	require.Equal(t, http.StatusOK, recorder.Code)
	conversations, err := h.btw.Conversations(context.Background(), taskID(t))
	require.NoError(t, err)
	require.Len(t, conversations, 1)
	require.Len(t, conversations[0].Turns, 1)
	body := recorder.Body.String()
	assert.Contains(t, body, "data-btw-open")
	assert.Contains(t, body, `href="`+state.BtwQuestionTabPath(taskID(t).String(), conversations[0].ID)+`"`)
	assert.Contains(t, body, "data-dock-link")
	assert.Contains(t, body, `data-dock-title="What is left?"`)
	assert.NotContains(t, body, "btw-thread")
	assert.NotContains(t, body, "Half done", "the answer is read in its tab")
	assert.Equal(t, int32(0), h.agent.sends.Load(), "a btw question never reaches the main agent")
	assert.Equal(t, int32(0), h.agent.starts.Load())
}

func TestBtwPostRefusesTheQuestionWithItsStatusAndAsksNothing(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		target     string
		message    string
		btwCapable bool
		task       func(t *testing.T) *models.Task
		wantStatus int
		wantText   string
	}{
		"empty question": {
			message: "   ", btwCapable: true, task: runningBtwTask,
			wantStatus: http.StatusBadRequest, wantText: "The question is empty.",
		},
		"question over the limit": {
			message: strings.Repeat("a", 4001), btwCapable: true, task: runningBtwTask,
			wantStatus: http.StatusBadRequest, wantText: "The question is too long.",
		},
		"runtime without btw": {
			message: "What now?", btwCapable: false, task: runningBtwTask,
			wantStatus: http.StatusConflict, wantText: "This agent does not support btw.",
		},
		"task never started": {
			message: "What now?", btwCapable: true,
			task: func(t *testing.T) *models.Task {
				task := runningBtwTask(t)
				task.WorktreePath = ""
				task.Status = models.StatusBacklog
				return task
			},
			wantStatus: http.StatusConflict, wantText: "The task has no session to ask about.",
		},
		"unknown task": {
			message: "What now?", btwCapable: true,
			task:       func(*testing.T) *models.Task { return nil },
			wantStatus: http.StatusNotFound, wantText: "The task does not exist.",
		},
		"task identifier not valid": {
			target: "/tasks/not-a-uuid/btw", message: "What now?", btwCapable: true, task: runningBtwTask,
			wantStatus: http.StatusBadRequest, wantText: "The task identifier is not valid.",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newBtwHarness(t, &btwForkDouble{answer: "unused"}, tc.btwCapable, tc.task(t))
			target := tc.target
			if target == "" {
				target = btwTarget(t)
			}

			recorder := h.serve(http.MethodPost, target, btwQuestion(tc.message))

			assert.Equal(t, tc.wantStatus, recorder.Code)
			assert.Contains(t, recorder.Body.String(), tc.wantText)
			assert.Equal(t, 0, threadTurns(h, t), "a refused question adds no turn")
			assert.Equal(t, int32(0), h.agent.sends.Load())
		})
	}
}

func TestBtwPostWhileAnAnswerStreamsIsBusyAndOpensNoTab(t *testing.T) {
	t.Parallel()
	fork := &btwForkDouble{answer: "Half", release: make(chan struct{})}
	h := newBtwHarness(t, fork, true, runningBtwTask(t))
	require.Equal(t, http.StatusOK, h.serve(http.MethodPost, btwTarget(t), btwQuestion("first")).Code)

	recorder := h.serve(http.MethodPost, btwTarget(t), btwQuestion("second"))

	assert.Equal(t, http.StatusConflict, recorder.Code)
	body := recorder.Body.String()
	assert.Contains(t, body, "A btw answer is still being written.")
	assert.NotContains(t, body, "data-btw-open")
	assert.Equal(t, 1, threadTurns(h, t))
	close(fork.release)
}

// The thread is no longer read or discarded over HTTP: leaving the btw mode cancels nothing.
func TestBtwOnlyTakesQuestions(t *testing.T) {
	t.Parallel()
	h := newBtwHarness(t, &btwForkDouble{}, true, runningBtwTask(t))

	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		assert.Equal(t, http.StatusMethodNotAllowed, h.serve(method, btwTarget(t), nil).Code, method)
	}
}

// A question asked from the composer tells the list and the entry of the actions, which show it without a reload.
func TestBtwPostAnnouncesTheAskedQuestionToTheListAndTheEntry(t *testing.T) {
	t.Parallel()
	fork := &btwForkDouble{answer: "respuesta", release: make(chan struct{})}
	h := newBtwHarness(t, fork, true, runningBtwTask(t))
	t.Cleanup(func() { close(fork.release) })

	rec := h.serve(http.MethodPost, btwTarget(t), btwQuestion("¿Qué cambió?"))

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "btw-questions-changed", rec.Header().Get("HX-Trigger"))
}

// A refused question changes no list, so it announces nothing.
func TestBtwPostAnnouncesNothingWhenTheQuestionIsRefused(t *testing.T) {
	t.Parallel()
	h := newBtwHarness(t, &btwForkDouble{}, true, runningBtwTask(t))

	rec := h.serve(http.MethodPost, btwTarget(t), btwQuestion("   "))

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Empty(t, rec.Header().Get("HX-Trigger"))
}
