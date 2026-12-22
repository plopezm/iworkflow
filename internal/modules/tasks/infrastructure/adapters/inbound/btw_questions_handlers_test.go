package inbound

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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

func (f btwQuestionsFake) Questions(context.Context, models.TaskID) ([]models.StoredBtwQuestion, error) {
	return f.questions, f.err
}

// Question answers the stored question with the id; any other id is not found, as the use case answers it.
func (f btwQuestionsFake) Question(_ context.Context, _ models.TaskID, questionID string) (models.StoredBtwQuestion, error) {
	for _, question := range f.questions {
		if question.ID == questionID {
			return question, nil
		}
	}
	return models.StoredBtwQuestion{}, werrors.ErrBtwQuestionNotFound
}

// storedBtwQuestion is a question of the task asked at a fixed time, with the given status.
func storedBtwQuestion(id string, text string, status models.BtwTurnStatus, answer string) models.StoredBtwQuestion {
	return models.StoredBtwQuestion{
		ID:       id,
		Question: text,
		Answer:   answer,
		Status:   status,
		AskedAt:  time.Date(2026, 12, 22, 10, 15, 0, 0, time.UTC),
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
	threads := btwThreadsFake{ok: true, thread: models.BtwThread{Turns: []models.BtwTurn{
		{ID: "q-1", Question: "¿Uno?", Answer: "parcial", Status: models.BtwTurnStreaming},
	}}}
	h := NewDetailHandlers(DetailUseCases{BtwQuestions: store, BtwThreads: threads}, time.Now)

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
