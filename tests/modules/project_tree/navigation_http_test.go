package projecttree_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/presentation/state"
)

// The JSON contract of the code navigation endpoints, which the editor reads (T4). These types are the wire shape, written
// out here so a change of the answer fails a test.

type wireDefinitions struct {
	Name      string           `json:"name"`
	Results   []wireDefinition `json:"results"`
	Truncated bool             `json:"truncated"`
}

type wireDefinition struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Path string `json:"path"`
	Line int    `json:"line"`
	Rank string `json:"rank"`
}

type wireReferences struct {
	Name      string          `json:"name"`
	Results   []wireReference `json:"results"`
	Truncated bool            `json:"truncated"`
}

type wireReference struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Length  int    `json:"length"`
	Snippet string `json:"snippet"`
}

type wireError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// getJSON sends a GET with the query values and returns the status, the content type and the body.
func getJSON(t *testing.T, router http.Handler, path string, values url.Values) (int, string, []byte) {
	t.Helper()
	recorder := send(router, http.MethodGet, path+"?"+values.Encode(), nil)
	return recorder.Code, recorder.Header().Get("Content-Type"), recorder.Body.Bytes()
}

// The definitions endpoint answers the ranked candidates of a name as JSON.
func TestDefinitionsEndpointAnswersRankedCandidatesAsJSON(t *testing.T) {
	module, scope, _ := navFixture(t, goFixture)
	router := chi.NewRouter()
	module.Routes(router)

	status, contentType, body := getJSON(t, router, state.PathNavDefinitions, url.Values{
		"scope": {scope.Wire()}, "name": {"Render"}, "file": {"app/main.go"},
	})

	require.Equal(t, http.StatusOK, status, string(body))
	assert.Contains(t, contentType, "application/json")
	var got wireDefinitions
	require.NoError(t, json.Unmarshal(body, &got))
	assert.Equal(t, "Render", got.Name)
	assert.False(t, got.Truncated)
	require.Len(t, got.Results, 4)
	assert.Equal(t, wireDefinition{Name: "Render", Kind: "function", Path: "app/main.go", Line: 5, Rank: "same_file"}, got.Results[0])
	assert.Equal(t, "imported", got.Results[1].Rank)
}

// A name nothing declares answers an empty list, never null, so the editor can read it without a check.
func TestDefinitionsEndpointAnswersAnEmptyListForAnUnknownName(t *testing.T) {
	module, scope, _ := navFixture(t, goFixture)
	router := chi.NewRouter()
	module.Routes(router)

	status, _, body := getJSON(t, router, state.PathNavDefinitions, url.Values{"scope": {scope.Wire()}, "name": {"Nothing"}})

	require.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{"name":"Nothing","results":[],"truncated":false}`, string(body))
}

// The references endpoint answers the whole-word matches with their column and length.
func TestReferencesEndpointAnswersWholeWordMatches(t *testing.T) {
	module, scope, _ := navFixture(t, map[string]string{
		"app/main.go":     "package app\n\nfunc Render() {}\n\nfunc Use() { Render() }\n",
		"app/renderer.go": "package app\n\nfunc Renderer() {}\n",
	})
	router := chi.NewRouter()
	module.Routes(router)

	status, _, body := getJSON(t, router, state.PathNavReferences, url.Values{"scope": {scope.Wire()}, "name": {"Render"}})

	require.Equal(t, http.StatusOK, status, string(body))
	var got wireReferences
	require.NoError(t, json.Unmarshal(body, &got))
	require.Len(t, got.Results, 2)
	assert.Equal(t, wireReference{Path: "app/main.go", Line: 3, Column: 6, Length: 6, Snippet: "func Render() {}"}, got.Results[0])
	assert.Equal(t, "app/main.go", got.Results[1].Path)
	assert.Equal(t, 5, got.Results[1].Line)
	assert.False(t, got.Truncated)
}

// The imports endpoint answers the files of the import on the line, as path and line.
func TestImportsEndpointAnswersTheFilesOfTheImport(t *testing.T) {
	module, scope, _ := navFixture(t, importFixtures["go"])
	router := chi.NewRouter()
	module.Routes(router)

	status, _, body := getJSON(t, router, state.PathNavImports, url.Values{"scope": {scope.Wire()}, "file": {"app/main.go"}, "line": {"5"}})

	require.Equal(t, http.StatusOK, status, string(body))
	assert.JSONEq(t, `{"file":"app/main.go","line":5,"results":[{"path":"lib/util.go","line":1},{"path":"lib/view.templ","line":1}],"truncated":false}`, string(body))
}

// An import of an external dependency answers an empty list with 200, not an error.
func TestImportsEndpointAnswersAnEmptyListForAnExternalImport(t *testing.T) {
	module, scope, _ := navFixture(t, importFixtures["go"])
	router := chi.NewRouter()
	module.Routes(router)

	status, _, body := getJSON(t, router, state.PathNavImports, url.Values{"scope": {scope.Wire()}, "file": {"app/main.go"}, "line": {"6"}})

	require.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{"file":"app/main.go","line":6,"results":[],"truncated":false}`, string(body))
}

// Every failure answers a JSON error with a code: a bad request is 400, a workspace that does not exist is 404.
func TestNavigationEndpointsAnswerBadRequestsAndMissingWorkspacesAsJSONErrors(t *testing.T) {
	module, scope, _ := navFixture(t, goFixture)
	router := chi.NewRouter()
	module.Routes(router)
	missing := models.WorkspaceScope(uuid.New())
	tests := []struct {
		name   string
		path   string
		values url.Values
		status int
		code   string
	}{
		{name: "no scope", path: state.PathNavDefinitions, values: url.Values{"name": {"Render"}}, status: http.StatusBadRequest, code: "invalid_request"},
		{name: "a name of two words", path: state.PathNavDefinitions, values: url.Values{"scope": {scope.Wire()}, "name": {"Render Page"}}, status: http.StatusBadRequest, code: "invalid_request"},
		{name: "an empty reference name", path: state.PathNavReferences, values: url.Values{"scope": {scope.Wire()}, "name": {""}}, status: http.StatusBadRequest, code: "invalid_request"},
		{name: "a line that is not a number", path: state.PathNavImports, values: url.Values{"scope": {scope.Wire()}, "file": {"a.go"}, "line": {"x"}}, status: http.StatusBadRequest, code: "invalid_request"},
		{name: "a line below one", path: state.PathNavImports, values: url.Values{"scope": {scope.Wire()}, "file": {"a.go"}, "line": {"0"}}, status: http.StatusBadRequest, code: "invalid_request"},
		{name: "a file that leaves the project", path: state.PathNavImports, values: url.Values{"scope": {scope.Wire()}, "file": {"../a.go"}, "line": {"1"}}, status: http.StatusBadRequest, code: "invalid_request"},
		{name: "a workspace that does not exist", path: state.PathNavDefinitions, values: url.Values{"scope": {missing.Wire()}, "name": {"Render"}}, status: http.StatusNotFound, code: "not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, contentType, body := getJSON(t, router, tt.path, tt.values)

			assert.Equal(t, tt.status, status, string(body))
			assert.Contains(t, contentType, "application/json")
			var got wireError
			require.NoError(t, json.Unmarshal(body, &got))
			assert.Equal(t, tt.code, got.Error.Code)
			assert.NotEmpty(t, got.Error.Message)
		})
	}
}

// A node that predates the navigation routes answers 426 with the message that asks the user to update it, and a node that
// is offline answers 503, so the editor can tell them apart.
func TestNavigationEndpointsReportAnOldOrOfflineNode(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{name: "old node", err: treeerrors.NodeNeedsUpdate(), status: http.StatusUpgradeRequired, code: "node_needs_update"},
		{name: "offline node", err: treeerrors.NodeOffline(), status: http.StatusServiceUnavailable, code: "node_offline"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node := &recordingNode{navErr: tt.err}
			module, taskID, _ := remoteModule(t, node)
			router := chi.NewRouter()
			module.Routes(router)

			status, _, body := getJSON(t, router, state.PathNavDefinitions, url.Values{"scope": {models.TaskScope(taskID).Wire()}, "name": {"Render"}})

			assert.Equal(t, tt.status, status, string(body))
			var got wireError
			require.NoError(t, json.Unmarshal(body, &got))
			assert.Equal(t, tt.code, got.Error.Code)
			assert.NotEmpty(t, got.Error.Message)
		})
	}
}
