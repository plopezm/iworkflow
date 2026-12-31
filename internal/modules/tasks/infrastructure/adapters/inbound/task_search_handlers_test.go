package inbound_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	httpinbound "iworkflow/internal/modules/tasks/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/tasks/presentation/state"
)

const searchTaskID = "7d3c2b1a-0000-4000-8000-0000000000bb"

type fakeSearchTasks struct {
	task models.Task
	err  error
}

func (f fakeSearchTasks) Execute(context.Context, models.TaskID) (models.Task, error) {
	return f.task, f.err
}

// fakeTaskSearcher answers the search and the preview, and records the queries it was asked.
type fakeTaskSearcher struct {
	projects   []state.SearchProject
	err        error
	preview    state.SearchPreview
	previewErr error
	queries    []string
}

func (f *fakeTaskSearcher) Search(_ context.Context, _ models.TaskID, query string) ([]state.SearchProject, error) {
	f.queries = append(f.queries, query)
	return f.projects, f.err
}

func (f *fakeTaskSearcher) Preview(context.Context, models.TaskID, string, string, int, int) (state.SearchPreview, error) {
	return f.preview, f.previewErr
}

// searchRouter mounts the search endpoints over the given task reader and searcher.
func searchRouter(tasks httpinbound.TaskSearchTasks, searcher httpinbound.TaskSearcher) *chi.Mux {
	router := chi.NewRouter()
	httpinbound.NewTaskSearchHandlers(httpinbound.TaskSearchUseCases{Tasks: tasks, Search: searcher}).Mount(router)
	return router
}

// serve sends a request as a chosen English client and returns the answer.
func serve(t *testing.T, router http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En, Chosen: true})
	req := httptest.NewRequest(http.MethodGet, target, nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func runningTask(t *testing.T) models.Task {
	t.Helper()
	id, err := models.ParseTaskID(searchTaskID)
	require.NoError(t, err)
	return models.Task{ID: id, Title: "Arregla el login", Status: models.StatusRunning}
}

func loginProjects() []state.SearchProject {
	return []state.SearchProject{{
		Name:  "Arregla el login",
		Scope: "task:t1",
		Files: []state.SearchFile{{Path: "src/login.go", Positions: []int{4, 5}, InName: true, URL: "/tasks/" + searchTaskID + "/file?path=src%2Flogin.go"}},
	}}
}

// A query answers with the results of the query, marked with the query and the filter they answer, so the page can drop a
// late answer to a query that is no longer typed.
func TestTaskSearchAnswersTheQueryWithItsResultsAndMarksWhichQueryItAnswers(t *testing.T) {
	t.Parallel()
	searcher := &fakeTaskSearcher{projects: loginProjects()}
	router := searchRouter(fakeSearchTasks{task: runningTask(t)}, searcher)

	rec := serve(t, router, "/tasks/"+searchTaskID+"/search?scope=sc1&q=login&cat=all")

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `data-search-reply`)
	assert.Contains(t, body, `data-q="login"`)
	assert.Contains(t, body, `data-cat="all"`)
	assert.Contains(t, body, `data-task-search-option`)
	assert.Contains(t, body, `data-key="task:t1:src/login.go"`)
	assert.Contains(t, body, `data-url="/tasks/`+searchTaskID+`/file?path=src%2Flogin.go"`)
	assert.Equal(t, []string{"login"}, searcher.queries)
}

// The window highlights the matched characters of a name: the hits are marked, not the whole name.
func TestTaskSearchHighlightsTheMatchedCharacters(t *testing.T) {
	t.Parallel()
	router := searchRouter(fakeSearchTasks{task: runningTask(t)}, &fakeTaskSearcher{projects: loginProjects()})

	body := serve(t, router, "/tasks/"+searchTaskID+"/search?scope=sc1&q=login&cat=files").Body.String()

	assert.Contains(t, body, `<mark class="task-search-hit">lo</mark>`, "the matched runes 4 and 5 of src/login.go")
}

// An empty query asks nothing: the window shows its hint and no project is searched.
func TestTaskSearchOfAnEmptyQueryAsksNoProject(t *testing.T) {
	t.Parallel()
	searcher := &fakeTaskSearcher{projects: loginProjects()}
	router := searchRouter(fakeSearchTasks{task: runningTask(t)}, searcher)

	rec := serve(t, router, "/tasks/"+searchTaskID+"/search?scope=sc1&q=+&cat=all")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, searcher.queries)
	assert.NotContains(t, rec.Body.String(), `data-task-search-option`)
}

// A query over the limit is refused before any project is asked.
func TestTaskSearchRefusesAQueryOverTheLimitBeforeAskingAnyProject(t *testing.T) {
	t.Parallel()
	searcher := &fakeTaskSearcher{projects: loginProjects()}
	router := searchRouter(fakeSearchTasks{task: runningTask(t)}, searcher)
	long := strings.Repeat("a", state.MaxSearchQuery+1)

	rec := serve(t, router, "/tasks/"+searchTaskID+"/search?scope=sc1&q="+long+"&cat=all")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, searcher.queries)
	assert.Contains(t, rec.Body.String(), "The search is too long.")
}

// A failure of the search says so in the window, and its text stays out of the page.
func TestTaskSearchAnswersAFailureWithoutItsText(t *testing.T) {
	t.Parallel()
	router := searchRouter(fakeSearchTasks{task: runningTask(t)}, &fakeTaskSearcher{err: errors.New("secret internal detail")})

	rec := serve(t, router, "/tasks/"+searchTaskID+"/search?scope=sc1&q=login&cat=all")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "The search could not be completed.")
	assert.NotContains(t, rec.Body.String(), "secret internal detail")
	assert.Contains(t, rec.Body.String(), `data-search-reply`, "the error answers the same query, so the page keeps it")
}

// The actions of a task with a worktree are navigation only: the terminal and the IDE; never a finish, merge or delete.
func TestTaskSearchOffersTheTerminalAndTheIDEOnlyWithAWorktree(t *testing.T) {
	t.Parallel()
	router := searchRouter(fakeSearchTasks{task: runningTask(t)}, &fakeTaskSearcher{})

	body := serve(t, router, "/tasks/"+searchTaskID+"/search?scope=sc1&q=ter&cat=actions").Body.String()

	assert.Contains(t, body, `data-search-action="terminal"`)
	assert.NotContains(t, body, `data-search-action="merge"`)
	assert.NotContains(t, body, `data-search-action="finish"`)
	assert.NotContains(t, body, `data-search-action="discard"`)
}

func TestTaskSearchOffersNoTerminalForATaskWithoutAWorktree(t *testing.T) {
	t.Parallel()
	task := runningTask(t)
	task.Status = models.StatusMerged
	router := searchRouter(fakeSearchTasks{task: task}, &fakeTaskSearcher{})

	body := serve(t, router, "/tasks/"+searchTaskID+"/search?scope=sc1&q=ter&cat=actions").Body.String()

	assert.NotContains(t, body, `data-search-action="terminal"`)
}

func TestTaskSearchOfAnUnknownTaskIsNotFound(t *testing.T) {
	t.Parallel()
	router := searchRouter(fakeSearchTasks{err: werrors.NotFound("")}, &fakeTaskSearcher{})

	rec := serve(t, router, "/tasks/"+searchTaskID+"/search?scope=sc1&q=login")

	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestTaskSearchOfAnInvalidTaskIsNotFound(t *testing.T) {
	t.Parallel()
	router := searchRouter(fakeSearchTasks{task: runningTask(t)}, &fakeTaskSearcher{})

	rec := serve(t, router, "/tasks/not-a-task/search?q=login")

	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// The preview shows the lines around the line of a hit, with that line marked and the key of the file it shows.
func TestTaskPreviewShowsTheLinesAroundTheLineOfAHit(t *testing.T) {
	t.Parallel()
	searcher := &fakeTaskSearcher{preview: state.SearchPreview{
		Path:  "src/login.go",
		Total: 5,
		Lines: []state.SearchPreviewLine{{Number: 2, Text: "two"}, {Number: 3, Text: "three", Current: true}},
	}}
	router := searchRouter(fakeSearchTasks{task: runningTask(t)}, searcher)

	rec := serve(t, router, "/tasks/"+searchTaskID+"/search/preview?scope=task:t1&path=src/login.go&line=3")

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `data-preview-key="task:t1:src/login.go"`)
	assert.Contains(t, body, `data-preview-current`)
	assert.Contains(t, body, "three")
}

func TestTaskPreviewNeedsAScopeAndAPath(t *testing.T) {
	t.Parallel()
	router := searchRouter(fakeSearchTasks{task: runningTask(t)}, &fakeTaskSearcher{})

	rec := serve(t, router, "/tasks/"+searchTaskID+"/search/preview?scope=task:t1")

	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestTaskPreviewFailureDoesNotShowItsText(t *testing.T) {
	t.Parallel()
	router := searchRouter(fakeSearchTasks{task: runningTask(t)}, &fakeTaskSearcher{previewErr: errors.New("secret path /etc")})

	rec := serve(t, router, "/tasks/"+searchTaskID+"/search/preview?scope=task:t1&path=a.go&line=1")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "The preview could not be loaded.")
	assert.NotContains(t, rec.Body.String(), "secret path")
}
