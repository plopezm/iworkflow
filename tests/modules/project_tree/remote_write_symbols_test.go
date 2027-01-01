package projecttree_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/modules/project_tree/application"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/infrastructure/di"
	"iworkflow/internal/modules/project_tree/presentation/state"
)

// postStatus sends a form to the route and returns the status and the body of the answer.
func postStatus(t *testing.T, router http.Handler, path string, form url.Values) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// remoteModule builds the module with one task on node-1 whose copy on this PC is local, and the node the test sets.
func remoteModule(t *testing.T, node *recordingNode) (*di.Module, uuid.UUID, string) {
	t.Helper()
	local := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(local, "a.txt"), []byte("original"), 0o600))
	taskID := uuid.New()
	module := di.NewModule(di.Deps{
		Workspaces:    mapLookup{},
		Tasks:         mapLookup{taskID: {Name: "remote", Path: local, NodeID: "node-1"}},
		NodeWorktrees: node,
	})
	return module, taskID, local
}

// A save of a task file is sent to its node with the version the editor loaded, and this PC's copy is never written.
func TestRemoteTaskSaveIsSentToItsNodeAndNeverWritesThisPC(t *testing.T) {
	node := &recordingNode{}
	module, taskID, local := remoteModule(t, node)
	router := chi.NewRouter()
	module.Routes(router)
	version := models.FileVersion("original")

	status, _ := postStatus(t, router, state.PathFile, url.Values{
		"scope":   {models.TaskScope(taskID).Wire()},
		"path":    {"a.txt"},
		"content": {"changed"},
		"version": {version},
	})

	assert.Less(t, status, http.StatusBadRequest)
	assert.Equal(t, []nodeWrite{{relative: "a.txt", content: "changed", version: version}}, node.writes)
	content, err := os.ReadFile(filepath.Join(local, "a.txt"))
	require.NoError(t, err)
	assert.Equal(t, "original", string(content), "this PC's copy of the task file is untouched")
}

// A file the node reports as changed is answered as a conflict, as a local save answers it.
func TestRemoteTaskSaveConflictIsAnsweredAsAConflict(t *testing.T) {
	node := &recordingNode{writeErr: treeerrors.FileConflict("disk-version")}
	module, taskID, _ := remoteModule(t, node)
	router := chi.NewRouter()
	module.Routes(router)

	status, _ := postStatus(t, router, state.PathFile, url.Values{
		"scope":   {models.TaskScope(taskID).Wire()},
		"path":    {"a.txt"},
		"content": {"changed"},
		"version": {models.FileVersion("original")},
	})

	assert.Equal(t, http.StatusConflict, status)
}

// A node that predates the write route is named in the language of the request, so the user updates the node.
func TestRemoteTaskSaveOnAnOldNodeAsksToUpdateTheNode(t *testing.T) {
	node := &recordingNode{writeErr: treeerrors.NodeNeedsUpdate()}
	module, taskID, _ := remoteModule(t, node)
	router := chi.NewRouter()
	router.Use(withLocale(i18n.De))
	module.Routes(router)

	_, body := postStatus(t, router, state.PathFile, url.Values{
		"scope":   {models.TaskScope(taskID).Wire()},
		"path":    {"a.txt"},
		"content": {"changed"},
		"version": {models.FileVersion("original")},
	})

	assert.Contains(t, body, "aktualisiert", "the save names the node that needs an update, in German")
}

// A symbol search of a task on a node is answered by the node, and the node is not read for it.
func TestRemoteTaskSymbolSearchIsAnsweredByItsNode(t *testing.T) {
	want, err := models.NewSymbol("Render", models.KindFunction, "app/main.go", 3)
	require.NoError(t, err)
	node := &recordingNode{symbols: []models.Symbol{want}}
	module, taskID, _ := remoteModule(t, node)

	got, err := module.SearchSymbols.Execute(context.Background(), models.TaskScope(taskID), "rend", 5)

	require.NoError(t, err)
	assert.Equal(t, []models.Symbol{want}, got)
	require.Len(t, node.symbolCalls, 1)
	assert.Equal(t, "rend", node.symbolCalls[0].Text())
	assert.Equal(t, 5, node.symbolCalls[0].Limit())
	assert.Equal(t, 0, node.calls, "the symbol search does not read the node's files")
}

// PRESERVE: a save of a local workspace still writes this PC's file and never reaches a node.
func TestWorkspaceSaveStaysLocal(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("original"), 0o600))
	wsID := uuid.New()
	node := &recordingNode{}
	module := di.NewModule(di.Deps{
		Workspaces:    mapLookup{wsID: {Name: "demo", Path: dir}},
		Tasks:         mapLookup{},
		NodeWorktrees: node,
	})
	router := chi.NewRouter()
	module.Routes(router)

	status, _ := postStatus(t, router, state.PathFile, url.Values{
		"scope":   {models.WorkspaceScope(wsID).Wire()},
		"path":    {"a.txt"},
		"content": {"changed"},
		"version": {models.FileVersion("original")},
	})

	assert.Less(t, status, http.StatusBadRequest)
	content, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	require.NoError(t, err)
	assert.Equal(t, "changed", string(content))
	assert.Empty(t, node.writes)
}

// A symbol search of a local workspace is answered by the local index, which finds a declaration in a tracked file.
func TestWorkspaceSymbolSearchIsAnsweredByTheLocalIndex(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package app\n\nfunc Render() {}\n"), 0o600))
	gitIn(t, dir, "add", "main.go")
	wsID := uuid.New()
	module := di.NewModule(di.Deps{
		Workspaces:    mapLookup{wsID: {Name: "demo", Path: dir}},
		Tasks:         mapLookup{},
		NodeWorktrees: &recordingNode{},
	})

	got, err := module.SearchSymbols.Execute(context.Background(), models.WorkspaceScope(wsID), "rend", 5)

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "Render", got[0].Name())
	assert.Equal(t, "main.go", got[0].Path())
}

// The node and this PC compute the same version of a file, so an editor saved on either side agrees on what changed.
func TestNodeAndThisPCAgreeOnTheFileVersion(t *testing.T) {
	for _, content := range []string{"", "v1", "héllo\nmundo\n", strings.Repeat("x", 4096)} {
		assert.Equal(t, models.FileVersion(content), relayproto.FileVersion(content), "content of %d bytes", len(content))
	}
}

// The node and this PC share their limits: the protocol copies of the symbol limits and the save cap are the module's.
func TestNodeAndThisPCShareTheirLimits(t *testing.T) {
	assert.Equal(t, models.MaxSymbolQueryLength, relayproto.MaxSymbolQueryLength)
	assert.Equal(t, models.MaxSymbolResults, relayproto.MaxSymbolResults)
	assert.Equal(t, application.MaxNodeWriteBytes, relayproto.MaxWriteFileBytes)
}
