//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/web"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// BtwQuestionsReader reads the stored btw conversations of a task. *application.Btw satisfies it.
type BtwQuestionsReader interface {
	Conversations(ctx context.Context, id models.TaskID) ([]models.BtwConversation, error)
	Conversation(ctx context.Context, id models.TaskID, conversationID string) (models.BtwConversation, error)
}

// BtwAsker asks the btw questions of a task: a new conversation from the list's box, or a follow-up in a window. *application.Btw
// satisfies it.
type BtwAsker interface {
	Ask(ctx context.Context, id models.TaskID, raw string) (models.StoredBtwQuestion, error)
	FollowUp(ctx context.Context, id models.TaskID, conversationID string, raw string) (models.StoredBtwQuestion, error)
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

// btwQuestionTab is the window of one conversation of a task. An address that is not a task identifier shows the error.
func (h *DetailHandlers) btwQuestionTab(ctx context.Context, rawID string, conversationID string) templ.Component {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	page, err := h.btwQuestionPage(ctx, id, conversationID, newScope())
	if err != nil {
		return shared.ErrorText(err.Error())
	}
	page.CanAsk = h.btwAskable(ctx, id)
	return components.BtwQuestionBody(page)
}

// btwQuestionTitle is the title of the window: the first question of its conversation on one line, or the plain name when
// it cannot be read.
func (h *DetailHandlers) btwQuestionTitle(ctx context.Context, rawID string, conversationID string) string {
	id, err := models.ParseTaskID(rawID)
	if err != nil {
		return components.BtwQuestionFallbackTitle(ctx)
	}
	page, err := h.btwQuestionPage(ctx, id, conversationID, "")
	if err != nil || !page.Found {
		return components.BtwQuestionFallbackTitle(ctx)
	}
	return state.BtwQuestionTitle(page.Conversation.Turns[0].Question)
}

// btwQuestionBody answers the turns of a conversation again while its answer is written. A failed read is shown in their
// place. Only the turns are answered: the box of the window is outside them and keeps what was typed.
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
	web.Render(w, r, http.StatusOK, components.BtwConversationTurns(page))
}

// btwQuestionPage reads one conversation of a task as its window shows it. A conversation that the task does not have is not
// found. The answer being written is its live text: the store keeps the answer only when it ends.
func (h *DetailHandlers) btwQuestionPage(ctx context.Context, id models.TaskID, conversationID string, scope string) (state.BtwQuestionPage, error) {
	page := state.BtwQuestionPage{Scope: scope, TaskID: id.String()}
	if h.uc.BtwQuestions == nil {
		return page, nil
	}
	conversation, err := h.uc.BtwQuestions.Conversation(ctx, id, conversationID)
	if errors.Is(err, werrors.ErrBtwQuestionNotFound) {
		return page, nil
	}
	if err != nil {
		return page, err //nolint:wrapcheck // the read error is the text shown in place
	}
	page.Found = true
	page.Conversation = btwConversationView(ctx, conversation, h.liveAnswer(id))
	return page, nil
}

// liveAnswer is the answer the task is writing, or nil when none is. The reader is optional.
func (h *DetailHandlers) liveAnswer(id models.TaskID) *models.StoredBtwQuestion {
	if h.uc.BtwLive == nil {
		return nil
	}
	live, ok := h.uc.BtwLive.Live(id)
	if !ok {
		return nil
	}
	return &live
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
	view.CanAsk = h.btwAskable(ctx, id)
	return components.BtwQuestionsBody(view)
}

// btwAskable tells whether the task takes a btw question now: the ask use case is wired, the runtime answers btw and the
// task has a live agent. A finished task keeps its list, but asks nothing.
func (h *DetailHandlers) btwAskable(ctx context.Context, id models.TaskID) bool {
	if h.uc.BtwAsk == nil || h.uc.Get == nil {
		return false
	}
	task, err := h.uc.Get.Execute(ctx, id)
	return err == nil && h.canBtw(task) && task.Status.AcceptsMessages()
}

// askBtwQuestion asks the question of the ask box of the list, and answers the list again with the new question in it.
// A refused question answers the list with its notice, so the reader keeps the list and sees why it was refused.
func (h *DetailHandlers) askBtwQuestion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusBadRequest, shared.ErrorText(msgInvalidTask.T(ctx)))
		return
	}
	question, err := dto.ParseBtwQuestion(w, r)
	if err != nil {
		slog.Warn("could not read the btw question of the list", "task_id", id.String(), "error", err)
		h.answerListWithNotice(w, r, id, scope, http.StatusBadRequest, msgBtwForm.T(ctx))
		return
	}
	if h.uc.BtwAsk == nil {
		h.answerListWithNotice(w, r, id, scope, http.StatusConflict, msgBtwUnsupported.T(ctx))
		return
	}
	if _, err := h.uc.BtwAsk.Ask(ctx, id, question); err != nil {
		status, text := btwRefusal(ctx, id, err)
		h.answerListWithNotice(w, r, id, scope, status, text)
		return
	}
	w.Header().Set("HX-Trigger", state.BtwQuestionsChangedEvent)
	h.answerListWithNotice(w, r, id, scope, http.StatusOK, "")
}

// answerListWithNotice answers the list of the questions with the status and the notice. A list that cannot be read is
// replaced by the notice alone.
func (h *DetailHandlers) answerListWithNotice(w http.ResponseWriter, r *http.Request, id models.TaskID, scope string, status int, notice string) {
	view, err := h.btwQuestionsView(r.Context(), id, scope)
	if err != nil {
		web.Render(w, r, status, shared.ErrorText(err.Error()))
		return
	}
	web.Render(w, r, status, components.BtwQuestionsList(view, notice))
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
		summary = h.btwListSummary(ctx, id, h.btwListCanOffer(task))
	}
	web.Render(w, r, http.StatusOK, components.BtwEntry(scope, id.String(), summary)) //nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
}

// btwQuestionsView reads the list of a task as the page shows it: its conversations, newest first.
func (h *DetailHandlers) btwQuestionsView(ctx context.Context, id models.TaskID, scope string) (state.BtwQuestionsView, error) {
	conversations, err := h.btwConversationViews(ctx, id)
	if err != nil {
		return state.BtwQuestionsView{}, err
	}
	return state.NewBtwQuestionsView(scope, id.String(), conversations, false), nil
}

// btwListSummary is what the entry of the actions shows: whether it is offered, and the answers being written. A failed
// read is logged, and the entry is offered by the runtime alone.
func (h *DetailHandlers) btwListSummary(ctx context.Context, id models.TaskID, canBtw bool) state.BtwListSummary {
	conversations, err := h.btwConversationViews(ctx, id)
	if err != nil {
		web.LogError(ctx, "could not read the btw questions of the actions", err, "task_id", id.String())
		conversations = nil
	}
	return state.NewBtwListSummary(canBtw, conversations)
}

// btwConversationViews reads the conversations of a task as views, newest first. A page without the store has none.
func (h *DetailHandlers) btwConversationViews(ctx context.Context, id models.TaskID) ([]state.BtwConversationView, error) {
	if h.uc.BtwQuestions == nil {
		return nil, nil
	}
	conversations, err := h.uc.BtwQuestions.Conversations(ctx, id)
	if err != nil {
		return nil, err //nolint:wrapcheck // the read error is the text shown in place
	}
	live := h.liveAnswer(id)
	views := make([]state.BtwConversationView, 0, len(conversations))
	for _, conversation := range conversations {
		views = append(views, btwConversationView(ctx, conversation, live))
	}
	return views, nil
}

// btwConversationView maps a stored conversation to the view the page draws: its turns oldest first, each translated, and
// the time its first question was asked. A turn that is being written shows its live text.
func btwConversationView(ctx context.Context, conversation models.BtwConversation, live *models.StoredBtwQuestion) state.BtwConversationView {
	view := state.BtwConversationView{ID: conversation.ID}
	for _, stored := range conversation.Turns {
		turn := stored
		if live != nil && live.ID == stored.ID {
			turn = *live
		}
		view.Turns = append(view.Turns, state.BtwTurnView{
			Question: turn.Question,
			Answer:   turn.Answer,
			Status:   btwStatus(turn.Status),
			Error:    btwTurnError(ctx, turn.Error),
		})
	}
	if len(conversation.Turns) > 0 {
		view.AskedAt = conversation.Turns[0].AskedAt.Local().Format(btwTimeLayout)
	}
	return view
}

// askBtwFollowUp asks the follow-up of a window: its question goes to the fork with the answered turns of the conversation.
// The answer is the notice of the box, so a refused question shows why and keeps the text the reader typed.
func (h *DetailHandlers) askBtwFollowUp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scope := state.SanitizeScope(r.URL.Query().Get("scope"))
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusBadRequest, components.BtwFollowUpNotice(scope, msgInvalidTask.T(ctx)))
		return
	}
	question, err := dto.ParseBtwQuestion(w, r)
	if err != nil {
		slog.Warn("could not read the btw follow-up", "task_id", id.String(), "error", err)
		web.Render(w, r, http.StatusBadRequest, components.BtwFollowUpNotice(scope, msgBtwForm.T(ctx)))
		return
	}
	if h.uc.BtwAsk == nil {
		web.Render(w, r, http.StatusConflict, components.BtwFollowUpNotice(scope, msgBtwUnsupported.T(ctx)))
		return
	}
	if _, err := h.uc.BtwAsk.FollowUp(ctx, id, chi.URLParam(r, "qid"), question); err != nil {
		status, text := btwRefusal(ctx, id, err)
		web.Render(w, r, status, components.BtwFollowUpNotice(scope, text))
		return
	}
	// The window and the list learn of the new turn from the event; the box has nothing to say.
	w.Header().Set("HX-Trigger", state.BtwQuestionsChangedEvent)
	web.Render(w, r, http.StatusOK, components.BtwFollowUpNotice(scope, ""))
}
