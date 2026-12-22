package inbound

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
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

func (f btwQuestionsFake) Question(context.Context, models.TaskID, string) (models.StoredBtwQuestion, error) {
	return models.StoredBtwQuestion{}, errors.New("not used by the list")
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
