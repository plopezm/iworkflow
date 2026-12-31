package app

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	projecttreestate "iworkflow/internal/modules/project_tree/presentation/state"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
)

// The editor of a file of a related project, opened from the file panel of a task. The project_tree module serves the editor
// for any workspace, so the composition root guards it: the workspace must be related to the task named in the route, and the
// scope of the request must be that workspace. Only then the editor of project_tree answers, with routes that stay under the
// task, so its saves and polls come back here.

// relatedFileRoute is the editor of a related project's file: GET loads it, POST saves it.
const relatedFileRoute = "/tasks/{id}/related/{workspaceID}/file"

// relatedFileStateRoute answers the state of that editor while it is open.
const relatedFileStateRoute = relatedFileRoute + "/state"

// relatedFileAccess says whether a workspace may be opened under a task. *taskSearch satisfies it.
type relatedFileAccess interface {
	canOpenWorkspace(ctx context.Context, id tasksmodels.TaskID, workspaceID uuid.UUID) (bool, error)
}

// relatedEditor serves the editor of a file: the body, the save and the state. projecttree's RoutedFiles satisfies it.
type relatedEditor interface {
	Body(w http.ResponseWriter, r *http.Request)
	Save(w http.ResponseWriter, r *http.Request)
	State(w http.ResponseWriter, r *http.Request)
}

// relatedFiles mounts the guarded editor of the files of related projects.
type relatedFiles struct {
	access  relatedFileAccess
	editors func(routes projecttreestate.FileRoutes) relatedEditor
}

// Mount registers the guarded editor endpoints.
func (f relatedFiles) Mount(r chi.Router) {
	r.Get(relatedFileRoute, f.body)
	r.Post(relatedFileRoute, f.save)
	r.Post(relatedFileStateRoute, f.state)
}

func (f relatedFiles) body(w http.ResponseWriter, r *http.Request) {
	if editor, ok := f.guard(w, r); ok {
		editor.Body(w, r)
	}
}

func (f relatedFiles) save(w http.ResponseWriter, r *http.Request) {
	if editor, ok := f.guard(w, r); ok {
		editor.Save(w, r)
	}
}

func (f relatedFiles) state(w http.ResponseWriter, r *http.Request) {
	if editor, ok := f.guard(w, r); ok {
		editor.State(w, r)
	}
}

// guard checks the route and the request, and returns the editor under the routes of the task and the workspace. A task or
// a workspace that cannot be read, a workspace that is not related to the task, and a request whose scope is another
// workspace are all answered with 404: the editor is not offered for them.
func (f relatedFiles) guard(w http.ResponseWriter, r *http.Request) (relatedEditor, bool) {
	taskID, err := tasksmodels.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return nil, false
	}
	workspaceID, err := uuid.Parse(chi.URLParam(r, "workspaceID"))
	if err != nil {
		http.NotFound(w, r)
		return nil, false
	}
	// FormValue parses the body of a save once; the editor reads the same parsed form afterwards.
	if r.FormValue("scope") != workspaceID.String() {
		http.NotFound(w, r)
		return nil, false
	}
	allowed, err := f.access.canOpenWorkspace(r.Context(), taskID, workspaceID)
	if err != nil {
		slog.Error("could not check the related projects of a task", "task_id", taskID.String(), "error", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return nil, false
	}
	if !allowed {
		http.NotFound(w, r)
		return nil, false
	}
	base := "/tasks/" + taskID.String() + "/related/" + workspaceID.String() + "/file"
	return f.editors(projecttreestate.FileRoutes{Body: base, Save: base, State: base + "/state"}), true
}
