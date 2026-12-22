//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/web"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// BtwQuestionsReader reads the stored btw questions of a task. *application.Btw satisfies it.
type BtwQuestionsReader interface {
	Questions(ctx context.Context, id models.TaskID) ([]models.StoredBtwQuestion, error)
	Question(ctx context.Context, id models.TaskID, questionID string) (models.StoredBtwQuestion, error)
}

// TaskBtwQuestionsRouteName is the dock route name of the list of the btw questions of a task.
const TaskBtwQuestionsRouteName = "task_btw_questions"

// TaskBtwQuestionRouteName is the dock route name of the answer tab of one btw question.
const TaskBtwQuestionRouteName = "task_btw_question"

// btwTimeLayout is how a question shows the time it was asked: local, to the minute.
const btwTimeLayout = "2006-01-02 15:04"

// btwQuestionRoutes are the dock routes of the btw questions of a task: the list tab, and one tab per question with its
// answer. A question tab takes the text of its question.
func (h *DetailHandlers) btwQuestionRoutes() []dock.Route {
	return []dock.Route{{
		Name:    TaskBtwQuestionsRouteName,
		Pattern: state.BtwQuestionsTabPattern,
		Icon:    "◇",
		Title: func(ctx context.Context, _ dock.Params) string {
			return components.BtwQuestionsTabTitle(ctx)
		},
		Render: func(ctx context.Context, params dock.Params) templ.Component {
			return h.btwQuestionsTab(ctx, params["id"])
		},
	}, {
		Name:    TaskBtwQuestionRouteName,
		Pattern: state.BtwQuestionTabPattern,
		Icon:    "◇",
		Title: func(ctx context.Context, params dock.Params) string {
			return h.btwQuestionTitle(ctx, params["id"], params["question"])
		},
		Render: func(ctx context.Context, params dock.Params) templ.Component {
			return h.btwQuestionTab(ctx, params["id"], params["question"])
		},
	}}
}

// btwQuestionTab is the answer tab of one question of a task. An address that is not a task identifier shows the error.
func (h *DetailHandlers) btwQuestionTab(ctx context.Context, rawID string, questionID string) templ.Component {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	page, err := h.btwQuestionPage(ctx, id, questionID, newScope())
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	return components.BtwQuestionBody(page)
}

// btwQuestionTitle is the title of the answer tab: its question on one line, or the plain name when it cannot be read.
func (h *DetailHandlers) btwQuestionTitle(ctx context.Context, rawID string, questionID string) string {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return components.BtwQuestionFallbackTitle(ctx)
	}
	page, err := h.btwQuestionPage(ctx, id, questionID, "")
	if err != nil || !page.Found {
		return components.BtwQuestionFallbackTitle(ctx)
	}
	return state.BtwQuestionTitle(page.Question.Turn.Question)
}

// btwQuestionBody answers the answer tab of a question again while its answer is written. A failed read is shown in its
// place.
func (h *DetailHandlers) btwQuestionBody(w http.ResponseWriter, r *http.Request) {
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	page, err := h.btwQuestionPage(r.Context(), id, chi.URLParam(r, "qid"), scope)
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	web.Render(w, r, http.StatusOK, components.BtwQuestionBody(page))
}

// btwQuestionPage reads the answer of one question of a task. A question that is not one of the task is not found. The
// answer of a question still streaming is the live text of its thread: the store keeps the answer only when it ends.
func (h *DetailHandlers) btwQuestionPage(ctx context.Context, id models.TaskID, questionID string, scope string) (state.BtwQuestionPage, error) {
	page := state.BtwQuestionPage{Scope: scope, TaskID: id.String()}
	if h.uc.BtwQuestions == nil {
		return page, nil
	}
	stored, err := h.uc.BtwQuestions.Question(ctx, id, questionID)
	if errors.Is(err, werrors.ErrBtwQuestionNotFound) {
		return page, nil
	}
	if err != nil {
		return page, err //nolint:wrapcheck // the read error is the text shown in place
	}
	page.Found = true
	page.Question = btwQuestionView(ctx, stored)
	page.Question.Turn = h.liveTurn(ctx, id, questionID, page.Question.Turn)
	return page, nil
}

// liveTurn is the turn of a question as its thread holds it, when the thread still does; otherwise the stored turn.
func (h *DetailHandlers) liveTurn(ctx context.Context, id models.TaskID, questionID string, stored state.BtwTurnView) state.BtwTurnView {
	if h.uc.BtwThreads == nil {
		return stored
	}
	thread, _ := h.uc.BtwThreads.Snapshot(id) // no thread leaves the zero thread, which holds no turn
	for _, turn := range thread.Turns {
		if turn.ID == questionID {
			return state.BtwTurnView{
				Question: turn.Question,
				Answer:   turn.Answer,
				Status:   btwStatus(turn.Status),
				Error:    btwTurnError(ctx, turn.Error),
			}
		}
	}
	return stored
}

// btwQuestionsTab is the list tab of a task. An address that is not a task identifier shows the error.
func (h *DetailHandlers) btwQuestionsTab(ctx context.Context, rawID string) templ.Component {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	view, err := h.btwQuestionsView(ctx, id, newScope())
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	return components.BtwQuestionsBody(view)
}

// btwQuestionsBody answers the list of the questions again, each time the task stream reports an event or an answer is
// written. A failed read is shown in its place.
func (h *DetailHandlers) btwQuestionsBody(w http.ResponseWriter, r *http.Request) {
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	view, err := h.btwQuestionsView(r.Context(), id, scope)
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	web.Render(w, r, http.StatusOK, components.BtwQuestionsList(view, ""))
}

// btwEntry answers the btw entry of the actions again, while an answer is written. A task that cannot be read answers an
// entry without a refresh, so it stops asking.
func (h *DetailHandlers) btwEntry(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusOK, shared.ErrorText(err.Error()))
		return
	}
	summary := state.BtwListSummary{}
	if task, err := h.uc.Get.Execute(ctx, id); err == nil {
		summary = h.btwListSummary(ctx, id, h.canBtw(task))
	}
	web.Render(w, r, http.StatusOK, components.BtwEntry(scope, id.String(), summary)) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}

// btwQuestionsView reads the list of a task as the page shows it: its questions, in the order the store gives them.
func (h *DetailHandlers) btwQuestionsView(ctx context.Context, id models.TaskID, scope string) (state.BtwQuestionsView, error) {
	questions, err := h.btwQuestionViews(ctx, id)
	if err != nil {
		return state.BtwQuestionsView{}, err
	}
	return state.NewBtwQuestionsView(scope, id.String(), questions, false), nil
}

// btwListSummary is what the entry of the actions shows: whether it is offered, and the answers being written. A failed
// read is logged, and the entry is offered by the runtime alone.
func (h *DetailHandlers) btwListSummary(ctx context.Context, id models.TaskID, canBtw bool) state.BtwListSummary {
	questions, err := h.btwQuestionViews(ctx, id)
	if err != nil {
		web.LogError(ctx, "could not read the btw questions of the actions", err, "task_id", id.String())
		questions = nil
	}
	return state.NewBtwListSummary(canBtw, questions)
}

// btwQuestionViews reads the stored questions of a task as views. A page without the store has none.
func (h *DetailHandlers) btwQuestionViews(ctx context.Context, id models.TaskID) ([]state.BtwQuestionView, error) {
	if h.uc.BtwQuestions == nil {
		return nil, nil
	}
	stored, err := h.uc.BtwQuestions.Questions(ctx, id)
	if err != nil {
		return nil, err //nolint:wrapcheck // the read error is the text shown in place
	}
	views := make([]state.BtwQuestionView, 0, len(stored))
	for _, question := range stored {
		views = append(views, btwQuestionView(ctx, question))
	}
	return views, nil
}

// btwQuestionView maps a stored question to the view the page draws: its turn, translated, and the time it was asked.
func btwQuestionView(ctx context.Context, question models.StoredBtwQuestion) state.BtwQuestionView {
	return state.BtwQuestionView{
		ID:      question.ID,
		AskedAt: question.AskedAt.Local().Format(btwTimeLayout),
		Turn: state.BtwTurnView{
			Question: question.Question,
			Answer:   question.Answer,
			Status:   btwStatus(question.Status),
			Error:    btwTurnError(ctx, question.Error),
		},
	}
}
