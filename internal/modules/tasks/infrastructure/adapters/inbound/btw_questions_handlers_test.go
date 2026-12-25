package inbound

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/i18n"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// btwQuestionsFake is the store of the questions of a task as the detail page reads it.
type btwQuestionsFake struct {
	questions []models.StoredBtwQuestion
	err       error
}

// Conversations groups the stored turns by conversation, the newest conversation first, as the use case does.
func (f btwQuestionsFake) Conversations(context.Context, models.TaskID) ([]models.BtwConversation, error) {
	var conversations []models.BtwConversation
	index := map[string]int{}
	for _, turn := range f.questions {
		at, ok := index[turn.ConversationID]
		if !ok {
			at = len(conversations)
			index[turn.ConversationID] = at
			conversations = append(conversations, models.BtwConversation{ID: turn.ConversationID})
		}
		conversations[at].Turns = append([]models.StoredBtwQuestion{turn}, conversations[at].Turns...)
	}
	return conversations, f.err
}

// Conversation answers the turns of the conversation; a conversation with none is not found, as the use case answers it.
func (f btwQuestionsFake) Conversation(_ context.Context, _ models.TaskID, conversationID string) (models.BtwConversation, error) {
	var turns []models.StoredBtwQuestion
	for _, turn := range f.questions {
		if turn.ConversationID == conversationID {
			turns = append([]models.StoredBtwQuestion{turn}, turns...)
		}
	}
	if len(turns) == 0 {
		return models.BtwConversation{}, werrors.ErrBtwQuestionNotFound
	}
	return models.BtwConversation{ID: conversationID, Turns: turns}, nil
}

// storedBtwQuestion is a question of the task asked at a fixed time, with the given status.
func storedBtwQuestion(id string, text string, status models.BtwTurnStatus, answer string) models.StoredBtwQuestion {
	return models.StoredBtwQuestion{
		ID:             id,
		ConversationID: id,
		Question:       text,
		Answer:         answer,
		Status:         status,
		AskedAt:        time.Date(2026, 12, 22, 10, 15, 0, 0, time.UTC),
	}
}

// serveDetailRoute answers one request of the detail handlers in the locale, through the mounted routes.
func serveDetailRoute(t *testing.T, h *DetailHandlers, locale i18n.Locale, target string) *httptest.ResponseRecorder {
	t.Helper()
	router := chi.NewRouter()
	h.Mount(router)
	req := httptest.NewRequest(http.MethodGet, target, nil).WithContext(inLanguage(locale))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// The list of the questions is read from the store, in the order the store gives, and it morphs on each refresh.
func TestBtwQuestionsBodyListsTheStoredQuestionsAndMorphsOnRefresh(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	store := btwQuestionsFake{questions: []models.StoredBtwQuestion{
		storedBtwQuestion("q-2", "¿Segunda?", models.BtwTurnDone, "Respuesta segunda"),
		storedBtwQuestion("q-1", "¿Primera?", models.BtwTurnFailed, ""),
	}}
	h := NewDetailHandlers(DetailUseCases{BtwQuestions: store}, time.Now)

	rec := serveDetailRoute(t, h, i18n.En, "/tasks/"+id+"/questions-body?scope=abc")

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `id="btw-questions-list-abc"`)
	assert.Contains(t, body, `data-dock-path="/tasks/`+id+`/questions/q-2"`)
	assert.Contains(t, body, "Respuesta segunda")
	assert.Contains(t, body, "Answered")
	assert.Contains(t, body, "Failed")
	assert.Contains(t, body, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, body, `hx-get="/tasks/`+id+`/questions-body?scope=abc"`)
}

// A failed read is shown in place of the list, and its text is the one the store gave.
func TestBtwQuestionsBodyShowsAFailedReadInPlace(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	h := NewDetailHandlers(DetailUseCases{BtwQuestions: btwQuestionsFake{err: errors.New("database is locked")}}, time.Now)

	rec := serveDetailRoute(t, h, i18n.En, "/tasks/"+id+"/questions-body?scope=abc")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "database is locked")
	assert.NotContains(t, rec.Body.String(), `id="btw-questions-list-abc"`)
}

// btwEntryHandlers serves a task that answers btw (or not) and has the given questions.
func btwEntryHandlers(task models.Task, btw bool, questions []models.StoredBtwQuestion) *DetailHandlers {
	return NewDetailHandlers(DetailUseCases{
		Get:             &tabsTaskFake{task: task},
		Events:          tabsHistoryFake{},
		ListAttachments: tabsAttachmentsFake{},
		Capabilities:    &capabilitiesFake{btw: btw},
		BtwQuestions:    btwQuestionsFake{questions: questions},
	}, time.Now)
}

// The entry answers its own count again while an answer is written, and keeps the scope of the actions it sits in.
func TestBtwEntryAnswersTheCountOfTheAnswersBeingWritten(t *testing.T) {
	t.Parallel()
	task := btwDetailTask(t)
	questions := []models.StoredBtwQuestion{
		storedBtwQuestion("q-1", "¿Uno?", models.BtwTurnStreaming, ""),
		storedBtwQuestion("q-2", "¿Dos?", models.BtwTurnStreaming, ""),
		storedBtwQuestion("q-3", "¿Tres?", models.BtwTurnDone, "ok"),
	}
	h := btwEntryHandlers(task, true, questions)

	rec := serveDetailRoute(t, h, i18n.En, "/tasks/"+task.ID.String()+"/btw-entry?scope=abc")

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `id="btw-entry-abc"`)
	assert.Contains(t, body, `badge-info">2<`)
	assert.Contains(t, body, `hx-get="/tasks/`+task.ID.String()+`/btw-entry?scope=abc"`)
}

// A finished task has no runtime that asks, but its questions stay consultable: the entry is offered for them.
func TestActionsOfferTheBtwQuestionsEntryToAFinishedTaskThatKeepsQuestions(t *testing.T) {
	t.Parallel()
	task := btwDetailTask(t)
	task.Status = models.StatusMerged
	h := btwEntryHandlers(task, false, []models.StoredBtwQuestion{storedBtwQuestion("q-1", "¿Uno?", models.BtwTurnDone, "ok")})

	rec := serveDetailRoute(t, h, i18n.En, "/tasks/"+task.ID.String()+"/actions?scope=abc")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `data-dock-path="/tasks/`+task.ID.String()+`/questions"`)
}

// Without a runtime that answers btw and without questions there is nothing to consult: no entry.
func TestActionsHideTheBtwQuestionsEntryWhenNoRuntimeAnswersAndNoQuestionExists(t *testing.T) {
	t.Parallel()
	task := btwDetailTask(t)
	h := btwEntryHandlers(task, false, nil)

	rec := serveDetailRoute(t, h, i18n.En, "/tasks/"+task.ID.String()+"/actions?scope=abc")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "/questions")
}

// btwQuestionRoute is the dock route of the answer tab of a question, as the detail tabs register it.
func btwQuestionRoute(t *testing.T, h *DetailHandlers) dock.Route {
	t.Helper()
	for _, candidate := range h.Tabs() {
		if candidate.Name == TaskBtwQuestionRouteName {
			return candidate
		}
	}
	require.FailNow(t, "the answer tab route is registered")
	return dock.Route{}
}

// The answer tab is named after its question, and shows the answer the store kept.
func TestBtwQuestionTabIsNamedAfterItsQuestionAndShowsItsStoredAnswer(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	store := btwQuestionsFake{questions: []models.StoredBtwQuestion{
		storedBtwQuestion("q-1", "¿Qué hace el hook de carga?", models.BtwTurnDone, "Lanza la sesión"),
	}}
	h := NewDetailHandlers(DetailUseCases{BtwQuestions: store}, time.Now)
	route := btwQuestionRoute(t, h)
	ctx := inLanguage(i18n.En)
	params := dock.Params{"id": id, "question": "q-1"}

	assert.Equal(t, "¿Qué hace el hook de carga?", route.Title(ctx, params))
	var out strings.Builder
	require.NoError(t, route.Render(ctx, params).Render(ctx, &out))
	assert.Contains(t, out.String(), "Lanza la sesión")
	assert.Contains(t, out.String(), "Answered")
}

// While the answer streams, the tab shows the text the fork has so far: the store only keeps it when the answer ends.
func TestBtwQuestionBodyShowsTheLiveTextOfAStreamingAnswer(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	store := btwQuestionsFake{questions: []models.StoredBtwQuestion{
		storedBtwQuestion("q-1", "¿Uno?", models.BtwTurnStreaming, ""),
	}}
	live := btwLiveFake{ok: true, turn: models.StoredBtwQuestion{ID: "q-1", ConversationID: "q-1", Question: "¿Uno?", Answer: "parcial", Status: models.BtwTurnStreaming}}
	h := NewDetailHandlers(DetailUseCases{BtwQuestions: store, BtwLive: live}, time.Now)

	rec := serveDetailRoute(t, h, i18n.En, "/tasks/"+id+"/question-body/q-1?scope=abc")

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "parcial")
	assert.Contains(t, body, `hx-get="/tasks/`+id+`/question-body/q-1?scope=abc"`)
	assert.Contains(t, body, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, body, "every 600ms")
}

// A question that is not one of the task, or that does not exist, is no longer in the list.
func TestBtwQuestionBodyOfAMissingQuestionSaysItIsGone(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	h := NewDetailHandlers(DetailUseCases{BtwQuestions: btwQuestionsFake{}}, time.Now)

	rec := serveDetailRoute(t, h, i18n.En, "/tasks/"+id+"/question-body/nope?scope=abc")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "This question is no longer in the list of the task.")
	assert.NotContains(t, rec.Body.String(), "every 600ms")
}

// btwAskFake asks the questions of the ask box and remembers them. err refuses every question.
type btwAskFake struct {
	err   error
	asked []string
}

func (f *btwAskFake) Ask(_ context.Context, _ models.TaskID, raw string) (models.StoredBtwQuestion, error) {
	f.asked = append(f.asked, raw)
	return models.StoredBtwQuestion{}, f.err
}

// FollowUp refuses or accepts a follow-up the same way the ask box does, and remembers its question.
func (f *btwAskFake) FollowUp(_ context.Context, _ models.TaskID, _ string, raw string) (models.StoredBtwQuestion, error) {
	f.asked = append(f.asked, raw)
	return models.StoredBtwQuestion{}, f.err
}

// postAskBox posts the ask box of the list to the handlers, in the locale.
func postAskBox(t *testing.T, h *DetailHandlers, locale i18n.Locale, target string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	router := chi.NewRouter()
	h.Mount(router)
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(inLanguage(locale))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// A question of the ask box is asked of the task, and the answer is the list again, with the new question in it.
func TestAskBoxAsksTheQuestionAndAnswersTheListWithIt(t *testing.T) {
	t.Parallel()
	id := newDiffTaskForTest(t).ID.String()
	ask := &btwAskFake{}
	store := btwQuestionsFake{questions: []models.StoredBtwQuestion{
		storedBtwQuestion("q-1", "¿Nueva?", models.BtwTurnStreaming, ""),
	}}
	h := NewDetailHandlers(DetailUseCases{BtwQuestions: store, BtwAsk: ask}, time.Now)

	rec := postAskBox(t, h, i18n.En, "/tasks/"+id+"/questions-ask?scope=abc", url.Values{"message": {"¿Nueva?"}})

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []string{"¿Nueva?"}, ask.asked)
	body := rec.Body.String()
	assert.Contains(t, body, `id="btw-questions-list-abc"`)
	assert.Contains(t, body, "¿Nueva?")
	assert.Contains(t, body, "every 600ms", "the new answer is written, so the list follows it")
	assert.Equal(t, "btw-questions-changed", rec.Header().Get("HX-Trigger"), "the entry of the actions learns of the question")
}

// A refused question keeps its status and its text, and answers the list with the notice, so the reader keeps the list.
func TestAskBoxRefusalsKeepTheirStatusAndTheirTextAndTheList(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		err    error
		status int
		text   string
	}{
		{"empty", werrors.ErrBtwQuestionEmpty, http.StatusBadRequest, "The question is empty."},
		{"too long", werrors.ErrBtwQuestionTooLong, http.StatusBadRequest, "The question is too long."},
		{"not runnable", werrors.ErrBtwNotRunnable, http.StatusConflict, "The task has no session to ask about."},
		{"unsupported", werrors.ErrBtwUnsupported, http.StatusConflict, "This agent does not support btw."},
		{"busy", werrors.ErrBtwBusy, http.StatusConflict, "A btw answer is still being written."},
		{"unexpected", errors.New("disk on fire"), http.StatusInternalServerError, "The btw question could not be answered."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			id := newDiffTaskForTest(t).ID.String()
			ask := &btwAskFake{err: tc.err}
			store := btwQuestionsFake{questions: []models.StoredBtwQuestion{storedBtwQuestion("q-1", "¿Hecha?", models.BtwTurnDone, "Sí")}}
			h := NewDetailHandlers(DetailUseCases{BtwQuestions: store, BtwAsk: ask}, time.Now)

			rec := postAskBox(t, h, i18n.En, "/tasks/"+id+"/questions-ask?scope=abc", url.Values{"message": {"x"}})

			assert.Equal(t, tc.status, rec.Code)
			assert.Contains(t, rec.Body.String(), tc.text)
			assert.Contains(t, rec.Body.String(), `id="btw-questions-list-abc"`, "the list stays, with the notice")
			assert.Contains(t, rec.Body.String(), "¿Hecha?")
			assert.NotContains(t, rec.Body.String(), "disk on fire", "an unexpected error keeps its text to the log")
		})
	}
}

// The list tab offers the ask box only to a task whose runtime answers btw and whose agent takes messages. A finished task
// keeps its list and asks nothing.
func TestBtwQuestionsTabOffersTheAskBoxOnlyToATaskThatTakesQuestions(t *testing.T) {
	t.Parallel()
	running := btwDetailTask(t)
	finished := btwDetailTask(t)
	finished.Status = models.StatusMerged
	store := btwQuestionsFake{}
	ask := &btwAskFake{}
	render := func(task models.Task) string {
		h := NewDetailHandlers(DetailUseCases{
			Get:          &tabsTaskFake{task: task},
			Capabilities: &capabilitiesFake{btw: true},
			BtwQuestions: store,
			BtwAsk:       ask,
		}, time.Now)
		route := dockRouteNamed(t, h, TaskBtwQuestionsRouteName)
		ctx := inLanguage(i18n.En)
		params := dock.Params{"id": task.ID.String()}
		var out strings.Builder
		require.NoError(t, route.Render(ctx, params).Render(ctx, &out))
		return out.String()
	}

	assert.Contains(t, render(running), `data-btw-form`)
	assert.NotContains(t, render(finished), `data-btw-form`)
	assert.Contains(t, render(finished), "New questions are asked from a running task whose agent answers btw.")
}

// dockRouteNamed is the dock route of the detail tabs with the given name.
func dockRouteNamed(t *testing.T, h *DetailHandlers, name string) dock.Route {
	t.Helper()
	for _, candidate := range h.Tabs() {
		if candidate.Name == name {
			return candidate
		}
	}
	require.FailNow(t, "the route is registered", name)
	return dock.Route{}
}
