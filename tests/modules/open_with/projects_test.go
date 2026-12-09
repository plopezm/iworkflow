package open_with_test

import (
	"net/http"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/open_with/domain/models"
	openwithdi "iworkflow/internal/modules/open_with/infrastructure/di"
)

// serveProjects composes the module over a task with the given editable projects.
func serveProjects(t *testing.T, projects []models.Project) http.Handler {
	t.Helper()
	router := chi.NewRouter()
	openwithdi.NewModule(openwithdi.Deps{DB: dbtest.New(t), Worktrees: worktrees{dir: t.TempDir(), projects: projects}}).Routes(router)
	return router
}

func TestLaunchInTheChosenProjectOpensThatProjectsFolder(t *testing.T) {
	api, web := t.TempDir(), t.TempDir()
	router := serveProjects(t, []models.Project{{ID: "p1", Label: "api", Path: api}, {ID: "p2", Label: "web", Path: web}})
	call(router, http.MethodPost, "/open-with/tasks/t1", url.Values{"name": {"Touch"}, "path": {"/bin/sh"}, "args": {"-c\ntouch started"}})
	id := firstLauncherID(t, call(router, http.MethodGet, "/open-with/tasks/t1", nil).Body.String())

	ok := call(router, http.MethodPost, "/open-with/tasks/t1/launchers/"+id+"/launch", url.Values{"project": {"p2"}})

	require.Contains(t, ok.Body.String(), `id="task-open-with"`)
	require.Eventually(t, func() bool { return fileExists(filepath.Join(web, "started")) }, 2e9, 20e6)
	require.False(t, fileExists(filepath.Join(api, "started")))
}

func TestLaunchInAProjectTheTaskDoesNotHaveShowsTheErrorAndStartsNothing(t *testing.T) {
	dir := t.TempDir()
	router := serveProjects(t, []models.Project{{ID: "p1", Label: "api", Path: dir}, {ID: "p2", Label: "web", Path: t.TempDir()}})
	call(router, http.MethodPost, "/open-with/tasks/t1", url.Values{"name": {"Touch"}, "path": {"/bin/sh"}, "args": {"-c\ntouch started"}})
	id := firstLauncherID(t, call(router, http.MethodGet, "/open-with/tasks/t1", nil).Body.String())

	response := call(router, http.MethodPost, "/open-with/tasks/t1/launchers/"+id+"/launch", url.Values{"project": {"stranger"}})

	require.Contains(t, response.Body.String(), "the project is not part of the task")
	require.NotContains(t, response.Body.String(), `id="task-open-with"></div>`)
	require.False(t, fileExists(filepath.Join(dir, "started")))
}

func TestDialogOfAMultiProjectTaskOffersEachProjectAndTheWholeTask(t *testing.T) {
	router := serveProjects(t, []models.Project{{ID: "p1", Label: "api", Path: t.TempDir()}, {ID: "p2", Label: "web", Path: t.TempDir()}})
	call(router, http.MethodPost, "/open-with/tasks/t1", url.Values{"name": {"Editor"}, "path": {"/bin/true"}})

	body := call(router, http.MethodGet, "/open-with/tasks/t1", nil).Body.String()

	require.Contains(t, body, `name="project"`)
	require.Contains(t, body, `value="p1"`)
	require.Contains(t, body, `value="p2"`)
	require.Contains(t, body, `<option value=""`)
}

func TestDialogOfASingleProjectTaskOffersNoProjectChoice(t *testing.T) {
	router, _ := serve(t)
	call(router, http.MethodPost, "/open-with/tasks/t1", url.Values{"name": {"Editor"}, "path": {"/bin/true"}})

	body := call(router, http.MethodGet, "/open-with/tasks/t1", nil).Body.String()

	require.NotContains(t, body, `name="project"`)
	require.NotContains(t, body, "hx-include")
}
