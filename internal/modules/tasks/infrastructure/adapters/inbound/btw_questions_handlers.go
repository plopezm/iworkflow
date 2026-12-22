//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/web"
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

// btwTimeLayout is how a question shows the time it was asked: local, to the minute.
const btwTimeLayout = "2006-01-02 15:04"

// btwQuestionRoutes are the dock routes of the btw questions of a task: the list tab.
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
	}}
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
