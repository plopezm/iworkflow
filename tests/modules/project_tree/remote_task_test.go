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
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
	"iworkflow/internal/modules/project_tree/infrastructure/di"
	"iworkflow/internal/modules/project_tree/presentation/state"
)

// recordingNode is the node of a remote task in these tests: it counts the reads it is asked for and answers nothing.
type recordingNode struct {
	calls int
}

var _ outbound.RemoteWorktreePort = (*recordingNode)(nil)

func (n *recordingNode) ReadFile(context.Context, models.ProjectScope, string) (models.ProjectFile, error) {
	n.calls++
	return models.ProjectFile{}, nil
}

func (n *recordingNode) BaseContent(context.Context, models.ProjectScope, string) (*string, error) {
	n.calls++
	return nil, nil //nolint:nilnil // the recording node knows no file
}

func (n *recordingNode) CheckImage(context.Context, models.ProjectScope, string) error {
	n.calls++
	return nil
}

func (n *recordingNode) ReadImage(context.Context, models.ProjectScope, string) (models.ProjectImage, error) {
	n.calls++
	return models.ProjectImage{}, nil
}

func (n *recordingNode) Changes(context.Context, models.ProjectScope) ([]models.GitChange, error) {
	n.calls++
	return nil, nil
}

func (n *recordingNode) Files(context.Context, models.ProjectScope) ([]string, error) {
	n.calls++
	return nil, nil
}

func (n *recordingNode) Search(context.Context, models.ProjectScope, models.ContentQuery) (models.ContentResult, error) {
	n.calls++
	return models.ContentResult{}, nil
}

// germanMarker is a fragment of the German refusal: it names the irelay node the task runs on.
const germanMarker string = "irelay-Knoten"

// withLocale puts the language of the request in its context, as the web middleware does for a browser.
func withLocale(locale i18n.Locale) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(i18n.WithState(r.Context(), i18n.State{Locale: locale, Chosen: true})))
		})
	}
}

// A task on an irelay node refuses a save and a git change in the language of the request, and never writes the copy on
// this PC: the worktree is changed by the agent on the node only (v1).
func TestRemoteTaskRefusesWritesInTheRequestLanguageAndNeverTouchesThisPC(t *testing.T) {
	local := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(local, "a.txt"), []byte("original"), 0o600))
	taskID := uuid.New()
	node := &recordingNode{}
	module := di.NewModule(di.Deps{
		Workspaces:    mapLookup{},
		Tasks:         mapLookup{taskID: {Name: "remote", Path: local, NodeID: "node-1"}},
		NodeWorktrees: node,
	})
	router := chi.NewRouter()
	router.Use(withLocale(i18n.De))
	module.Routes(router)
	scope := models.TaskScope(taskID).Wire()

	save := url.Values{"scope": {scope}, "path": {"a.txt"}, "content": {"changed"}}
	saveBody := post(t, router, state.PathFile, save)
	stage := url.Values{"scope": {scope}}
	stageBody := post(t, router, state.PathGitStage, stage)

	assert.Contains(t, saveBody, germanMarker, "the save shows the refusal in German")
	assert.Contains(t, stageBody, germanMarker, "the stage shows the refusal in German")
	content, err := os.ReadFile(filepath.Join(local, "a.txt"))
	require.NoError(t, err)
	assert.Equal(t, "original", string(content), "this PC's copy of the task file is untouched")
	// The views re-rendered after the refusal read the node; no write is ever sent to it, because its port has none.
}

// post sends a form to the route and returns the body of the answer.
func post(t *testing.T, router http.Handler, path string, form url.Values) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec.Body.String()
}
