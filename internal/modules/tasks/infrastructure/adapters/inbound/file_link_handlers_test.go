package inbound

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

type stubFileLink struct {
	link models.TaskFileLink
	ok   bool
	raw  string
}

func (s *stubFileLink) Execute(_ context.Context, _ models.TaskID, raw string) (models.TaskFileLink, bool) {
	s.raw = raw
	return s.link, s.ok
}

func getFileLink(t *testing.T, uc FileLinkUseCase, id string, path string) *httptest.ResponseRecorder {
	t.Helper()
	router := chi.NewRouter()
	NewOpenPathHandlers(nil).WithFileLink(uc).Mount(router)
	req := httptest.NewRequest(http.MethodGet, "/tasks/"+id+"/file-link?"+url.Values{"path": {path}}.Encode(), nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// A file of the task answers the panel target: the key the search uses for the file, its title, its editor URL and its line.
func TestFileLinkAnswersThePanelTargetOfAFileOfTheTask(t *testing.T) {
	t.Parallel()
	id, err := models.NewTaskID()
	require.NoError(t, err)
	uc := &stubFileLink{ok: true, link: models.TaskFileLink{Path: "src/main.go", Line: 12}}

	rec := getFileLink(t, uc, id.String(), "src/main.go:12")

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.Equal(t, "src/main.go:12", uc.raw)
	var reply map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reply))
	assert.Equal(t, map[string]any{
		"key":   "task:" + id.String() + ":src/main.go",
		"title": "main.go",
		"url":   "/tasks/" + id.String() + "/file?path=src%2Fmain.go&scope=" + id.String(),
		"line":  float64(12),
	}, reply)
}

// A file of a related project names its workspace in the key and in the editor URL, as the search does.
func TestFileLinkAnswersTheRelatedProjectTarget(t *testing.T) {
	t.Parallel()
	id, err := models.NewTaskID()
	require.NoError(t, err)
	uc := &stubFileLink{ok: true, link: models.TaskFileLink{WorkspaceID: "ws-api", Path: "pkg/x.go"}}

	rec := getFileLink(t, uc, id.String(), "/repos/api/pkg/x.go")

	require.Equal(t, http.StatusOK, rec.Code)
	var reply map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reply))
	assert.Equal(t, "ws-api:pkg/x.go", reply["key"])
	assert.Equal(t, "/tasks/"+id.String()+"/related/ws-api/file?path=pkg%2Fx.go&scope=ws-api", reply["url"])
	assert.Equal(t, float64(0), reply["line"])
}

// A path the panel cannot show is answered 404, so the page falls back to the system opener.
func TestFileLinkAnswers404WhenThePanelCannotShowThePath(t *testing.T) {
	t.Parallel()
	id, err := models.NewTaskID()
	require.NoError(t, err)

	rec := getFileLink(t, &stubFileLink{ok: false}, id.String(), "/etc/hostname")

	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Empty(t, rec.Body.String())
}

func TestFileLinkRejectsAnInvalidTaskID(t *testing.T) {
	t.Parallel()
	rec := getFileLink(t, &stubFileLink{ok: true}, "not-a-task", "a.go")

	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestFileLinkRejectsAnOverlongPath(t *testing.T) {
	t.Parallel()
	id, err := models.NewTaskID()
	require.NoError(t, err)
	uc := &stubFileLink{ok: true}

	rec := getFileLink(t, uc, id.String(), string(make([]byte, maxOpenPathBytes+1)))

	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	assert.Empty(t, uc.raw)
}
