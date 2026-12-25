//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	shared "iworkflow/internal/core/components"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/web"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The answers of the btw routes. The domain texts are not shown: each refusal has its text in every language.
var (
	msgBtwForm = i18n.Msg{
		En: "The question could not be read.",
		Es: "No se pudo leer la pregunta.",
		Zh: "无法读取问题。",
		De: "Die Frage konnte nicht gelesen werden.",
		Fr: "La question n’a pas pu être lue.",
	}
	msgBtwEmpty = i18n.Msg{
		En: "The question is empty.",
		Es: "La pregunta está vacía.",
		Zh: "问题为空。",
		De: "Die Frage ist leer.",
		Fr: "La question est vide.",
	}
	msgBtwTooLong = i18n.Msg{
		En: "The question is too long.",
		Es: "La pregunta es demasiado larga.",
		Zh: "问题太长。",
		De: "Die Frage ist zu lang.",
		Fr: "La question est trop longue.",
	}
	msgBtwUnsupported = i18n.Msg{
		En: "This agent does not support btw.",
		Es: "Este agente no admite btw.",
		Zh: "此智能体不支持 btw。",
		De: "Dieser Agent unterstützt btw nicht.",
		Fr: "Cet agent ne prend pas en charge btw.",
	}
	msgBtwNotRunnable = i18n.Msg{
		En: "The task has no session to ask about.",
		Es: "La tarea no tiene una sesión sobre la que preguntar.",
		Zh: "任务没有可询问的会话。",
		De: "Die Aufgabe hat keine Sitzung, zu der du fragen kannst.",
		Fr: "La tâche n’a pas de session sur laquelle poser la question.",
	}
	msgBtwBusy = i18n.Msg{
		En: "A btw answer is still being written.",
		Es: "Todavía se está escribiendo una respuesta btw.",
		Zh: "btw 回答仍在生成。",
		De: "Eine btw-Antwort wird noch geschrieben.",
		Fr: "Une réponse btw est encore en cours d’écriture.",
	}
	msgBtwConversationGone = i18n.Msg{
		En: "The btw conversation does not exist.",
		Es: "La conversación btw no existe.",
		Zh: "btw 对话不存在。",
		De: "Die btw-Unterhaltung existiert nicht.",
		Fr: "La conversation btw n’existe pas.",
	}
	msgBtwTaskNotFound = i18n.Msg{
		En: "The task does not exist.",
		Es: "La tarea no existe.",
		Zh: "任务不存在。",
		De: "Die Aufgabe existiert nicht.",
		Fr: "La tâche n’existe pas.",
	}
	msgBtwInternal = i18n.Msg{
		En: "The btw question could not be answered.",
		Es: "No se pudo responder a la pregunta btw.",
		Zh: "无法回答 btw 问题。",
		De: "Die btw-Frage konnte nicht beantwortet werden.",
		Fr: "La question btw n’a pas pu recevoir de réponse.",
	}
	// The texts a failed turn carries. The use case writes them in English; they are translated here, and any other
	// text (the message of a runtime error) is shown as it came.
	msgBtwNoAnswer = i18n.Msg{
		En: "The agent sent no answer.",
		Es: "El agente no envió respuesta.",
		Zh: "智能体没有返回回答。",
		De: "Der Agent hat keine Antwort geschickt.",
		Fr: "L’agent n’a envoyé aucune réponse.",
	}
	msgBtwTookTooLong = i18n.Msg{
		En: "The answer took too long.",
		Es: "La respuesta tardó demasiado.",
		Zh: "回答耗时过长。",
		De: "Die Antwort hat zu lange gedauert.",
		Fr: "La réponse a pris trop de temps.",
	}
	msgBtwStopped = i18n.Msg{
		En: "The answer was stopped.",
		Es: "La respuesta se detuvo.",
		Zh: "回答已停止。",
		De: "Die Antwort wurde angehalten.",
		Fr: "La réponse a été arrêtée.",
	}
	msgBtwInterrupted = i18n.Msg{
		En: "The answer was interrupted by a restart.",
		Es: "La respuesta se interrumpió al reiniciar la aplicación.",
		Zh: "回答因应用重启而中断。",
		De: "Die Antwort wurde durch einen Neustart unterbrochen.",
		Fr: "La réponse a été interrompue par un redémarrage.",
	}
	msgBtwTurnFailed = i18n.Msg{
		En: "The answer failed.",
		Es: "No se pudo responder.",
		Zh: "回答失败。",
		De: "Die Antwort ist fehlgeschlagen.",
		Fr: "La réponse a échoué.",
	}
)

// BtwUseCase is the btw use case as the handlers use it. *application.Btw satisfies it.
type BtwUseCase interface {
	Ask(ctx context.Context, id models.TaskID, raw string) (models.StoredBtwQuestion, error)
	FollowUp(ctx context.Context, id models.TaskID, conversationID string, raw string) (models.StoredBtwQuestion, error)
}

// BtwLiveReader reads the answer a task is writing. The window of a conversation shows its live text from it.
type BtwLiveReader interface {
	Live(id models.TaskID) (models.StoredBtwQuestion, bool)
}

// RuntimeCapabilityReader tells what the runtime of a task can do. The agent runtime router satisfies it.
type RuntimeCapabilityReader interface {
	RuntimeCapabilities(runtime *models.RuntimeID) models.AgentCapabilities
}

// BtwLaunchReader tells whether the launch recorded for a task has a btw adapter: the answer for a task that names no
// runtime. The agent runtime router satisfies it. A reader that does not answers no btw for such a task.
type BtwLaunchReader interface {
	BtwAvailable(taskID models.TaskID) bool
}

// BtwHandlers takes the btw questions of the composer. They go to the fork of the session, never to the main
// conversation, and their answers are read in the window of their conversation.
type BtwHandlers struct {
	uc BtwUseCase
}

// NewBtwHandlers builds the handlers over the btw use case.
func NewBtwHandlers(uc BtwUseCase) *BtwHandlers {
	return &BtwHandlers{uc: uc}
}

// Mount registers the route of the questions.
func (h *BtwHandlers) Mount(r chi.Router) {
	r.Post("/tasks/{id}/btw", h.ask)
}

// ask sends the question and answers with the link of its tab. A refused question answers with its status and its text.
func (h *BtwHandlers) ask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		web.Render(w, r, http.StatusBadRequest, shared.ErrorText(msgInvalidTask.T(ctx)))
		return
	}
	question, err := dto.ParseBtwQuestion(w, r)
	if err != nil {
		slog.Warn("could not read the btw question", "task_id", id.String(), "error", err)
		web.Render(w, r, http.StatusBadRequest, shared.ErrorText(msgBtwForm.T(ctx)))
		return
	}
	asked, err := h.uc.Ask(ctx, id, question)
	if err != nil {
		status, text := btwRefusal(ctx, id, err)
		web.Render(w, r, status, shared.ErrorText(text))
		return
	}
	// The list of the questions and the btw entry of the actions learn of the new question from the event.
	w.Header().Set("HX-Trigger", state.BtwQuestionsChangedEvent)
	web.Render(w, r, http.StatusOK, components.BtwOpened(id.String(), asked.ConversationID, asked.Question))
}

// btwRefusal maps the error of a question to its status and its text. An unexpected error is logged and answered
// generically, so the internal text never reaches the page.
func btwRefusal(ctx context.Context, id models.TaskID, err error) (int, string) {
	switch {
	case errors.Is(err, werrors.ErrBtwQuestionEmpty):
		return http.StatusBadRequest, msgBtwEmpty.T(ctx)
	case errors.Is(err, werrors.ErrBtwQuestionTooLong):
		return http.StatusBadRequest, msgBtwTooLong.T(ctx)
	case errors.Is(err, werrors.ErrBtwUnsupported):
		return http.StatusConflict, msgBtwUnsupported.T(ctx)
	case errors.Is(err, werrors.ErrBtwNotRunnable):
		return http.StatusConflict, msgBtwNotRunnable.T(ctx)
	case errors.Is(err, werrors.ErrBtwBusy):
		return http.StatusConflict, msgBtwBusy.T(ctx)
	case errors.Is(err, werrors.ErrBtwQuestionNotFound):
		return http.StatusNotFound, msgBtwConversationGone.T(ctx)
	case errors.Is(err, werrors.NotFound("")):
		return http.StatusNotFound, msgBtwTaskNotFound.T(ctx)
	default:
		slog.Error("could not answer the btw question", "task_id", id.String(), "error", err)
		return http.StatusInternalServerError, msgBtwInternal.T(ctx)
	}
}

// btwStatus maps the status of a turn to the page's. A turn that is neither streaming nor done is shown as failed,
// so it never looks like an answer that is still coming.
func btwStatus(status models.BtwTurnStatus) state.BtwStatus {
	switch status {
	case models.BtwTurnStreaming:
		return state.BtwStreaming
	case models.BtwTurnDone:
		return state.BtwDone
	default:
		return state.BtwFailed
	}
}

// btwTurnError translates the texts the use case gives a failed turn. Any other text is returned as it is.
func btwTurnError(ctx context.Context, text string) string {
	switch text {
	case "":
		return ""
	case "empty answer":
		return msgBtwNoAnswer.T(ctx)
	case "the answer took too long":
		return msgBtwTookTooLong.T(ctx)
	case "the answer failed":
		return msgBtwTurnFailed.T(ctx)
	case "the answer was stopped":
		return msgBtwStopped.T(ctx)
	case "the answer was interrupted by a restart":
		return msgBtwInterrupted.T(ctx)
	default:
		return text
	}
}
