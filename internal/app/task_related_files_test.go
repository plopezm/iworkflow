package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	projecttreestate "iworkflow/internal/modules/project_tree/presentation/state"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
)

// fakeRelatedAccess answers whether a workspace may be opened under a task.
type fakeRelatedAccess struct {
	allowed bool
	err     error
	checked int
}

func (f *fakeRelatedAccess) canOpenWorkspace(context.Context, tasksmodels.TaskID, uuid.UUID) (bool, error) {
	f.checked++
	return f.allowed, f.err
}

// fakeRelatedEditor records the routes the editor was given and answers 200 for each request.
type fakeRelatedEditor struct {
	routes []projecttreestate.FileRoutes
	calls  []string
}

func (f *fakeRelatedEditor) Body(w http.ResponseWriter, _ *http.Request) {
	f.calls = append(f.calls, "body")
	w.WriteHeader(http.StatusOK)
}

func (f *fakeRelatedEditor) Save(w http.ResponseWriter, _ *http.Request) {
	f.calls = append(f.calls, "save")
	w.WriteHeader(http.StatusOK)
}

func (f *fakeRelatedEditor) State(w http.ResponseWriter, _ *http.Request) {
	f.calls = append(f.calls, "state")
	w.WriteHeader(http.StatusOK)
}

// relatedFilesRouter mounts the guarded editor over the fakes and returns the router and the fakes.
func relatedFilesRouter(access *fakeRelatedAccess) (http.Handler, *fakeRelatedEditor) {
	editor := &fakeRelatedEditor{}
	files := relatedFiles{
		access: access,
		editors: func(routes projecttreestate.FileRoutes) relatedEditor {
			editor.routes = append(editor.routes, routes)
			return editor
		},
	}
	router := chi.NewRouter()
	files.Mount(router)
	return router, editor
}

func TestRelatedFileEditorOpensAFileOfARelatedProjectUnderTheTask(t *testing.T) {
	t.Parallel()
	taskID, err := tasksmodels.NewTaskID()
	require.NoError(t, err)
	workspace := uuid.New().String()
	access := &fakeRelatedAccess{allowed: true}
	router, editor := relatedFilesRouter(access)

	request := httptest.NewRequest(http.MethodGet, "/tasks/"+taskID.String()+"/related/"+workspace+"/file?"+url.Values{"scope": {workspace}, "path": {"a.go"}}.Encode(), nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, []string{"body"}, editor.calls)
	base := "/tasks/" + taskID.String() + "/related/" + workspace + "/file"
	assert.Equal(t, projecttreestate.FileRoutes{Body: base, Save: base, State: base + "/state"}, editor.routes[0],
		"the editor posts back under the task, so its saves and polls are guarded too")
}

func TestRelatedFileEditorSavesAndPollsUnderTheGuard(t *testing.T) {
	t.Parallel()
	taskID, err := tasksmodels.NewTaskID()
	require.NoError(t, err)
	workspace := uuid.New().String()
	router, editor := relatedFilesRouter(&fakeRelatedAccess{allowed: true})
	form := url.Values{"scope": {workspace}, "path": {"a.go"}, "content": {"package a"}}
	base := "/tasks/" + taskID.String() + "/related/" + workspace + "/file"

	for _, path := range []string{base, base + "/state"} {
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		assert.Equal(t, http.StatusOK, recorder.Code, path)
	}
	assert.Equal(t, []string{"save", "state"}, editor.calls)
}

// A workspace that is not related to the task is never offered, whatever its scope says.
func TestRelatedFileEditorRefusesAWorkspaceThatIsNotRelated(t *testing.T) {
	t.Parallel()
	taskID, err := tasksmodels.NewTaskID()
	require.NoError(t, err)
	workspace := uuid.New().String()
	router, editor := relatedFilesRouter(&fakeRelatedAccess{allowed: false})

	request := httptest.NewRequest(http.MethodGet, "/tasks/"+taskID.String()+"/related/"+workspace+"/file?"+url.Values{"scope": {workspace}, "path": {"secret.go"}}.Encode(), nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusNotFound, recorder.Code)
	assert.Empty(t, editor.calls)
}

// A request whose scope names another workspace than the route is refused: the editor serves only the route's workspace.
func TestRelatedFileEditorRefusesAScopeThatIsNotTheRouteWorkspace(t *testing.T) {
	t.Parallel()
	taskID, err := tasksmodels.NewTaskID()
	require.NoError(t, err)
	workspace := uuid.New().String()
	other := uuid.New().String()
	access := &fakeRelatedAccess{allowed: true}
	router, editor := relatedFilesRouter(access)

	request := httptest.NewRequest(http.MethodGet, "/tasks/"+taskID.String()+"/related/"+workspace+"/file?"+url.Values{"scope": {other}, "path": {"a.go"}}.Encode(), nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusNotFound, recorder.Code)
	assert.Empty(t, editor.calls)
}

func TestRelatedFileEditorAnswersAFailedCheckWithoutOpeningTheFile(t *testing.T) {
	t.Parallel()
	taskID, err := tasksmodels.NewTaskID()
	require.NoError(t, err)
	workspace := uuid.New().String()
	router, editor := relatedFilesRouter(&fakeRelatedAccess{err: errors.New("database is down")})

	request := httptest.NewRequest(http.MethodGet, "/tasks/"+taskID.String()+"/related/"+workspace+"/file?"+url.Values{"scope": {workspace}, "path": {"a.go"}}.Encode(), nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	assert.NotContains(t, recorder.Body.String(), "database", "the failure text stays in the log")
	assert.Empty(t, editor.calls)
}

func TestRelatedFileEditorRefusesAnInvalidTaskOrWorkspace(t *testing.T) {
	t.Parallel()
	workspace := uuid.New().String()
	access := &fakeRelatedAccess{allowed: true}
	router, editor := relatedFilesRouter(access)

	for _, path := range []string{
		"/tasks/not-a-task/related/" + workspace + "/file?scope=" + workspace,
		"/tasks/" + uuid.New().String() + "/related/not-a-workspace/file?scope=not-a-workspace",
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, http.StatusNotFound, recorder.Code, path)
	}
	assert.Empty(t, editor.calls)
	assert.Zero(t, access.checked, "an invalid route is refused before the related projects are read")
}
