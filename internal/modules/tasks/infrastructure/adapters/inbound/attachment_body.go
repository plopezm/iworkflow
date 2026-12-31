package inbound

import (
	"net/http"
	"regexp"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
)

// CreateTaskPath is the route that creates a task from the board form.
const CreateTaskPath = "/board/tasks"

// editTaskPath matches the route that saves the edit form of a task.
var editTaskPath = regexp.MustCompile(`^/tasks/[^/]+/update$`)

// TaskAttachmentBodyLimit gives the create and edit routes of a task the bound of the task form, so the files of the form
// are read whole. The form parser keeps that bound itself; every other route keeps the default limit of the server.
func TaskAttachmentBodyLimit() web.RouteBodyLimit {
	return web.RouteBodyLimit{Matches: takesTaskFiles, MaxBytes: dto.MaxTaskFormBytes}
}

// takesTaskFiles reports whether a request is a post of a task form that carries files.
func takesTaskFiles(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	return r.URL.Path == CreateTaskPath || editTaskPath.MatchString(r.URL.Path)
}
