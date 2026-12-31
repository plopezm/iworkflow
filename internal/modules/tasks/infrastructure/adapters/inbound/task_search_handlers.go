//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/web"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// The search window of a running task (S2, S4, S6). The window asks the results of a query and the preview of a hit; both
// answers are fragments the page morphs in. The search itself spans the worktree of the task and its related projects, which
// the project_tree module serves: the composition root injects it through TaskSearcher, so tasks never imports project_tree.

// TaskSearchRoute answers the results of a query of the window: GET with the query (q), the filter (cat) and the scope of the
// window (scope).
const TaskSearchRoute = "/tasks/{id}/search"

// TaskSearchPreviewRoute answers the preview of one hit: GET with its scope, its path and its line.
const TaskSearchPreviewRoute = "/tasks/{id}/search/preview"

// previewRadius is the number of lines of a preview on each side of its hit.
const previewRadius = state.PreviewRadius

// Texts of the search window. A failure is logged, not shown: its text is internal.
var (
	msgSearchTooLong = i18n.Msg{
		En: "The search is too long.",
		Es: "La búsqueda es demasiado larga.",
		Zh: "搜索内容太长。",
		De: "Die Suche ist zu lang.",
		Fr: "La recherche est trop longue.",
	}
	msgSearchFailed = i18n.Msg{
		En: "The search could not be completed.",
		Es: "No se pudo completar la búsqueda.",
		Zh: "无法完成搜索。",
		De: "Die Suche konnte nicht abgeschlossen werden.",
		Fr: "La recherche n’a pas pu être terminée.",
	}
	msgSearchUnavailable = i18n.Msg{
		En: "The search is not available.",
		Es: "La búsqueda no está disponible.",
		Zh: "搜索暂不可用。",
		De: "Die Suche ist nicht verfügbar.",
		Fr: "La recherche n’est pas disponible.",
	}
	msgPreviewFailed = i18n.Msg{
		En: "The preview could not be loaded.",
		Es: "No se pudo cargar la vista previa.",
		Zh: "无法加载预览。",
		De: "Die Vorschau konnte nicht geladen werden.",
		Fr: "L’aperçu n’a pas pu être chargé.",
	}
	msgActionChanges = i18n.Msg{
		En: "View the task changes",
		Es: "Ver cambios de la tarea",
		Zh: "查看任务变更",
		De: "Änderungen der Aufgabe anzeigen",
		Fr: "Voir les modifications de la tâche",
	}
	msgActionTerminal = i18n.Msg{
		En: "Open terminal in the worktree",
		Es: "Abrir terminal en el worktree",
		Zh: "在工作树中打开终端",
		De: "Terminal im Worktree öffnen",
		Fr: "Ouvrir le terminal dans le worktree",
	}
	msgActionIDE = i18n.Msg{
		En: "Open in the IDE",
		Es: "Abrir en el IDE",
		Zh: "在 IDE 中打开",
		De: "Im IDE öffnen",
		Fr: "Ouvrir dans l’IDE",
	}
)

// TaskSearchTasks reads the task a search window belongs to. *application.GetTask satisfies it.
type TaskSearchTasks interface {
	Execute(ctx context.Context, id models.TaskID) (models.Task, error)
}

// TaskSearcher is the search of a task over its worktree and its related projects, and the preview of one of their files.
// The composition root implements it over the project_tree module. Preview reads only the task's worktree and its related
// projects.
type TaskSearcher interface {
	Search(ctx context.Context, id models.TaskID, query string) ([]state.SearchProject, error)
	Preview(ctx context.Context, id models.TaskID, scope string, filePath string, line int, radius int) (state.SearchPreview, error)
}

// TaskSearchUseCases are what the search window reads.
type TaskSearchUseCases struct {
	Tasks  TaskSearchTasks
	Search TaskSearcher
}

// TaskSearchHandlers serves the search window of a running task.
type TaskSearchHandlers struct {
	uc TaskSearchUseCases
}

// NewTaskSearchHandlers builds the handlers over the use cases.
func NewTaskSearchHandlers(uc TaskSearchUseCases) *TaskSearchHandlers {
	return &TaskSearchHandlers{uc: uc}
}

// Mount registers the search endpoints.
func (h *TaskSearchHandlers) Mount(r chi.Router) {
	r.Get(TaskSearchRoute, h.results)
	r.Get(TaskSearchPreviewRoute, h.preview)
}

// results answers a query. An empty query asks nothing; a query over the limit is refused before any project is asked.
// A task that does not exist is not found; any other failure is answered in the window, with the same query, so the page
// keeps the answer for the text it shows.
func (h *TaskSearchHandlers) results(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	values := r.URL.Query()
	category := state.ParseSearchCategory(values.Get("cat"))
	reply := components.TaskSearchReply{
		TaskID:  id.String(),
		Scope:   values.Get("scope"),
		Query:   values.Get("q"),
		Results: state.BuildSearchResults(values.Get("q"), category, nil, nil),
	}
	trimmed := strings.TrimSpace(reply.Query)
	if trimmed == "" {
		web.Render(w, r, http.StatusOK, components.TaskSearchResults(reply))
		return
	}
	if utf8.RuneCountInString(trimmed) > state.MaxSearchQuery {
		reply.Error = msgSearchTooLong.T(ctx)
		web.Render(w, r, http.StatusOK, components.TaskSearchResults(reply))
		return
	}
	if h.uc.Search == nil {
		reply.Error = msgSearchUnavailable.T(ctx)
		web.Render(w, r, http.StatusOK, components.TaskSearchResults(reply))
		return
	}
	task, err := h.uc.Tasks.Execute(ctx, id)
	if err != nil {
		if errors.Is(err, werrors.NotFound("")) {
			http.NotFound(w, r)
			return
		}
		slog.Error("could not read the task of a search", "task_id", id.String(), "error", err)
		reply.Error = msgSearchFailed.T(ctx)
		web.Render(w, r, http.StatusOK, components.TaskSearchResults(reply))
		return
	}
	projects, err := h.uc.Search.Search(ctx, id, trimmed)
	if err != nil {
		slog.Error("could not search a task", "task_id", id.String(), "error", err)
		reply.Error = msgSearchFailed.T(ctx)
		web.Render(w, r, http.StatusOK, components.TaskSearchResults(reply))
		return
	}
	reply.Results = state.BuildSearchResults(trimmed, category, projects, searchActions(ctx, task))
	web.Render(w, r, http.StatusOK, components.TaskSearchResults(reply))
}

// preview answers the lines around one hit. The scope and the path are required; a request without them is refused.
func (h *TaskSearchHandlers) preview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	values := r.URL.Query()
	scope := values.Get("scope")
	filePath := values.Get("path")
	if h.uc.Search == nil {
		http.Error(w, http.StatusText(http.StatusServiceUnavailable), http.StatusServiceUnavailable)
		return
	}
	if scope == "" || filePath == "" {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	line, err := strconv.Atoi(values.Get("line"))
	if err != nil || line < 0 {
		line = 0
	}
	reply := components.TaskSearchPreviewReply{TaskID: id.String(), Key: state.SearchKey(scope, filePath)}
	preview, err := h.uc.Search.Preview(ctx, id, scope, filePath, line, previewRadius)
	if err != nil {
		slog.Error("could not preview a file of a task search", "task_id", id.String(), "error", err)
		reply.Error = msgPreviewFailed.T(ctx)
	} else {
		reply.Preview = preview
	}
	web.Render(w, r, http.StatusOK, components.TaskSearchPreview(reply))
}

// searchActions lists the actions the window offers for a task. Changes is a tab of the task; the terminal and the IDE need
// a worktree. None of them finishes, merges or deletes the task.
func searchActions(ctx context.Context, task models.Task) []state.SearchAction {
	actions := []state.SearchAction{{ID: "changes", Label: msgActionChanges.T(ctx)}}
	if task.Status.HasWorktree() {
		actions = append(actions,
			state.SearchAction{ID: "terminal", Label: msgActionTerminal.T(ctx)},
			state.SearchAction{ID: "open-with", Label: msgActionIDE.T(ctx)},
		)
	}
	return actions
}
