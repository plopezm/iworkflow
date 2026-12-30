package di_test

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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/folderpicker"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// recordingFolders is the list and create of the workspaces the bot picker is built over. It records the creations, so a
// test can see that a refused folder is never created.
type recordingFolders struct {
	created []string
}

func (f *recordingFolders) browser() folderpicker.Browser {
	return folderpicker.Browser{
		List: func(_ context.Context, path string) (folderpicker.Listing, error) {
			return folderpicker.Listing{Path: path, Entries: []folderpicker.Entry{{Name: "proyecto", Path: filepath.Join(path, "proyecto")}}}, nil
		},
		Create: func(_ context.Context, parent string, name string) (string, error) {
			f.created = append(f.created, filepath.Join(parent, name))
			return filepath.Join(parent, name), nil
		},
	}
}

// botPickerRouter mounts a bots module whose picker lists and creates through folders, with dataDir as the app data folder.
// postForm is a form POST as htmx sends it.
func postForm(path string, form url.Values) *http.Request {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request
}

func botPickerRouter(t *testing.T, dataDir string, folders *recordingFolders) http.Handler {
	t.Helper()
	module, err := di.NewModule(dbtest.New(t), dataDir, nil, di.WithFolderBrowser(folders.browser()))
	require.NoError(t, err)
	r := chi.NewRouter()
	module.Routes(r)
	return r
}

// TestBotFolderPickerSelectsAValidFolderIntoTheWorkdirField: a folder outside the data folder is chosen; the field the picker
// fills is the bot's assigned directory, swapped out of band.
func TestBotFolderPickerSelectsAValidFolderIntoTheWorkdirField(t *testing.T) {
	dataDir := t.TempDir()
	chosen := t.TempDir()
	router := botPickerRouter(t, dataDir, &recordingFolders{})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/bots/directories/select?workdir="+url.QueryEscape(chosen), nil))

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `<div id="bot-folder-picker-new"></div>`, "the picker is closed")
	assert.Contains(t, body, `id="bot-workdir-new"`)
	assert.Contains(t, body, `name="workdir"`)
	assert.Contains(t, body, `value="`+chosen+`"`)
	assert.Contains(t, body, `hx-swap-oob="morph"`, "the field is refreshed out of band, morphed")
}

// TestBotFolderPickerRefusesTheDataFolderAsWorkdir: the app data folder is never chosen for a bot, and the picker says why.
func TestBotFolderPickerRefusesTheDataFolderAsWorkdir(t *testing.T) {
	dataDir := t.TempDir()
	router := botPickerRouter(t, dataDir, &recordingFolders{})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/bots/directories/select?workdir="+url.QueryEscape(dataDir), nil))

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.NotContains(t, body, `id="bot-workdir-new"`, "the refused folder never reaches the field")
	assert.Contains(t, body, `name="workdir"`, "the picker stays open")
	assert.Contains(t, body, "data", "the refusal names the reason")
}

// TestBotFolderPickerSaysTheDataFolderRefusalInTheLanguageOfTheScreen: the refusal names its reason in the language of the request,
// and its log text (with the error prefix) stays out of the screen.
func TestBotFolderPickerSaysTheDataFolderRefusalInTheLanguageOfTheScreen(t *testing.T) {
	dataDir := t.TempDir()
	router := botPickerRouter(t, dataDir, &recordingFolders{})
	spanish := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		router.ServeHTTP(w, r.WithContext(i18n.WithState(r.Context(), i18n.Detect("iw-lang=es"))))
	})

	response := httptest.NewRecorder()
	spanish.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/bots/directories/select?workdir="+url.QueryEscape(dataDir), nil))

	body := response.Body.String()
	assert.Contains(t, body, "está dentro de la carpeta de datos de la app")
	assert.NotContains(t, body, "invalid bot")
}

// TestBotFolderPickerNeverCreatesInsideTheDataFolder: creating a folder inside the data folder is refused before the folder
// exists, so the create does not reach the filesystem and the bot's check still gates it.
func TestBotFolderPickerNeverCreatesInsideTheDataFolder(t *testing.T) {
	dataDir := t.TempDir()
	folders := &recordingFolders{}
	router := botPickerRouter(t, dataDir, folders)

	form := url.Values{"parent": {dataDir}, "name": {"oculta"}}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, postForm("/bots/directories/create", form))

	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), "data", "the refusal names the reason")
	assert.Empty(t, folders.created, "nothing is created inside the data folder")
	_, statErr := os.Stat(filepath.Join(dataDir, "oculta"))
	assert.True(t, os.IsNotExist(statErr))
}

// TestBotFolderPickerCreatesOutsideTheDataFolder: a folder created outside the data folder is listed as the picker's folder.
func TestBotFolderPickerCreatesOutsideTheDataFolder(t *testing.T) {
	dataDir := t.TempDir()
	parent := t.TempDir()
	folders := &recordingFolders{}
	router := botPickerRouter(t, dataDir, folders)

	form := url.Values{"parent": {parent}, "name": {"nuevo"}}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, postForm("/bots/directories/create", form))

	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, []string{filepath.Join(parent, "nuevo")}, folders.created)
	assert.Contains(t, response.Body.String(), `id="bot-folder-picker-new"`)
}
