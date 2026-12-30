package di_test

import (
	"context"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// knowledgeModule is the bots module of a test that picks knowledge sources: its server folders are folders, and its background
// ingests end with the test. It holds one provider, as folderModule does.
func knowledgeModule(t *testing.T, dataDir string, folders *recordingFolders) (*di.Module, string) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, os.MkdirAll(dataDir, 0o755))
	module, err := di.NewModule(dbtest.New(t), dataDir, nil, di.WithFolderBrowser(folders.browser()), di.WithLifetime(ctx))
	require.NoError(t, err)
	t.Cleanup(module.CloseKnowledge)
	_, err = module.CreateProvider.Execute(ctx, application.ProviderInput{
		Name: "Local", Kind: models.KindOpenAI, Credential: models.CredentialAPIKey, BaseURL: "http://127.0.0.1:1", Secret: "k",
	})
	require.NoError(t, err)
	providers, err := module.ListProviders.Execute(ctx)
	require.NoError(t, err)
	require.Len(t, providers, 1)
	return module, providers[0].ID()
}

// knowledgeRouter mounts the module's routes and answers one request.
func knowledgeRouter(t *testing.T, module *di.Module) chi.Router {
	t.Helper()
	r := chi.NewRouter()
	module.Routes(r)
	return r
}

func knowledgeServe(r http.Handler, method string, target string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	r.ServeHTTP(response, httptest.NewRequest(method, target, nil))
	return response
}

// writeKnowledgeFile puts a text file of the bot's directory on disk and returns its path.
func writeKnowledgeFile(t *testing.T, dir string, name string, text string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(text), 0o644))
	return path
}

// TestKnowledgePickerAddsAFileAsASourceInTheBackground: choosing a file answers at once with the picker closed and the sources card
// refreshed out of band; the file becomes a source of the bot when its ingest ends.
func TestKnowledgePickerAddsAFileAsASourceInTheBackground(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	workdir := filepath.Join(base, "proyecto")
	file := writeKnowledgeFile(t, workdir, "notes.md", "alpha beta gamma")
	module, provider := knowledgeModule(t, filepath.Join(base, "iwf"), &recordingFolders{})
	bot, err := module.CreateBot.Execute(ctx, botSpecIn(provider, workdir))
	require.NoError(t, err)
	router := knowledgeRouter(t, module)

	response := knowledgePost(router, "/bots/bot/"+bot.ID()+"/knowledge/picker/select", url.Values{"path": {file}})

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.NotContains(t, body, `id="modal-panel"`, "the picker closes at once")
	assert.Contains(t, body, `data-knowledge-sources`)
	assert.Contains(t, body, `hx-swap-oob="morph"`, "the card is refreshed out of band, morphed")
	assert.Eventually(t, func() bool {
		sources, err := module.ListKnowledge.Execute(ctx, bot.ID())
		return err == nil && len(sources) == 1
	}, 10*time.Second, 10*time.Millisecond, "the file becomes a source when its ingest ends")
	sources, err := module.ListKnowledge.Execute(ctx, bot.ID())
	require.NoError(t, err)
	assert.Equal(t, "file: "+file, sources[0].Label())
}

// TestKnowledgePickerRefusesAFileOutsideTheBotsDirectory: a file the bot may not read is refused with its reason, the picker stays
// open, and no source is started.
func TestKnowledgePickerRefusesAFileOutsideTheBotsDirectory(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	workdir := filepath.Join(base, "proyecto")
	require.NoError(t, os.MkdirAll(workdir, 0o755))
	outside := writeKnowledgeFile(t, filepath.Join(base, "otro"), "secreto.md", "no")
	module, provider := knowledgeModule(t, filepath.Join(base, "iwf"), &recordingFolders{})
	bot, err := module.CreateBot.Execute(ctx, botSpecIn(provider, workdir))
	require.NoError(t, err)
	router := knowledgeRouter(t, module)

	response := knowledgePost(router, "/bots/bot/"+bot.ID()+"/knowledge/picker/select", url.Values{"path": {outside}})

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `id="modal-panel"`, "the picker stays open")
	assert.Contains(t, body, "the path is outside the bot&#39;s directory and its workspaces", "the refusal says why, in the screen's words")
	assert.NotContains(t, body, "knowledge reads only inside", "the log text of the refusal stays out of the screen")
	assert.NotContains(t, body, `hx-swap-oob="morph"`, "the card is not refreshed: nothing was added")
	time.Sleep(50 * time.Millisecond)
	sources, err := module.ListKnowledge.Execute(ctx, bot.ID())
	require.NoError(t, err)
	assert.Empty(t, sources)
}

// TestKnowledgePickerListsTheFilesOfAFolder: the picker lists the regular files of a folder beside its sub-folders, and a file is
// chosen with the select route.
func TestKnowledgePickerListsTheFilesOfAFolder(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	workdir := filepath.Join(base, "proyecto")
	writeKnowledgeFile(t, workdir, "notes.md", "alpha")
	module, provider := knowledgeModule(t, filepath.Join(base, "iwf"), &recordingFolders{})
	bot, err := module.CreateBot.Execute(ctx, botSpecIn(provider, workdir))
	require.NoError(t, err)
	router := knowledgeRouter(t, module)

	response := knowledgeServe(router, http.MethodGet, "/bots/bot/"+bot.ID()+"/knowledge/picker?path="+url.QueryEscape(workdir))

	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `hx-post="/bots/bot/`+bot.ID()+`/knowledge/picker/select"`, "a choice is a POST")
	assert.Contains(t, response.Body.String(), "notes.md")
}

// TestKnowledgeSourcesRouteAnswersTheCardOnly: the refresh of the sources answers the card, not the whole tab, so the picker is
// left alone.
func TestKnowledgeSourcesRouteAnswersTheCardOnly(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	workdir := filepath.Join(base, "proyecto")
	require.NoError(t, os.MkdirAll(workdir, 0o755))
	module, provider := knowledgeModule(t, filepath.Join(base, "iwf"), &recordingFolders{})
	bot, err := module.CreateBot.Execute(ctx, botSpecIn(provider, workdir))
	require.NoError(t, err)
	router := knowledgeRouter(t, module)

	response := knowledgeServe(router, http.MethodGet, "/bots/bot/"+bot.ID()+"/knowledge/sources")

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `data-knowledge-sources`)
	assert.NotContains(t, body, `data-bot-knowledge`, "only the card is answered")
	assert.NotContains(t, body, `id="bot-knowledge-picker-`+hex.EncodeToString([]byte(bot.ID()))+`"`, "the picker is outside the card")
}

// TestKnowledgeTabHoldsTheSourcesCardBesideItsPicker: the knowledge tab of a bot shows the sources card and the picker that adds to
// it, before its memory and its skills.
func TestKnowledgeTabHoldsTheSourcesCardBesideItsPicker(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	workdir := filepath.Join(base, "proyecto")
	require.NoError(t, os.MkdirAll(workdir, 0o755))
	module, provider := knowledgeModule(t, filepath.Join(base, "iwf"), &recordingFolders{})
	bot, err := module.CreateBot.Execute(ctx, botSpecIn(provider, workdir))
	require.NoError(t, err)
	router := knowledgeRouter(t, module)

	response := knowledgeServe(router, http.MethodGet, "/bots/bot/"+bot.ID()+"/tab/knowledge")

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `data-knowledge-sources`)
	assert.Contains(t, body, `id="bot-knowledge-picker-`+hex.EncodeToString([]byte(bot.ID()))+`"`)
	assert.Less(t, indexOf(body, `data-knowledge-sources`), indexOf(body, `data-memory`), "the sources come before the memory")
}

func indexOf(s string, sub string) int {
	return strings.Index(s, sub)
}

// knowledgePost answers one form POST of the knowledge picker, as htmx sends it.
func knowledgePost(r http.Handler, target string, form url.Values) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.ServeHTTP(response, request)
	return response
}

// A choice starts an ingest, so a GET never makes one: the picker refuses it.
func TestKnowledgeChoiceIsNeverAGet(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	workdir := filepath.Join(base, "proyecto")
	file := writeKnowledgeFile(t, workdir, "notes.md", "alpha beta gamma")
	module, provider := knowledgeModule(t, filepath.Join(base, "iwf"), &recordingFolders{})
	bot, err := module.CreateBot.Execute(ctx, botSpecIn(provider, workdir))
	require.NoError(t, err)

	response := knowledgeServe(knowledgeRouter(t, module), http.MethodGet, "/bots/bot/"+bot.ID()+"/knowledge/picker/select?path="+url.QueryEscape(file))

	assert.Equal(t, http.StatusMethodNotAllowed, response.Code, "a GET does not choose a source")
}

// The knowledge picker creates folders under the same rules as the bots' folder picker: nothing is created in the data folder.
func TestKnowledgePickerRefusesCreatingInsideTheDataFolder(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	dataDir := filepath.Join(base, "iwf")
	workdir := filepath.Join(base, "proyecto")
	require.NoError(t, os.MkdirAll(workdir, 0o755))
	folders := &recordingFolders{}
	module, provider := knowledgeModule(t, dataDir, folders)
	bot, err := module.CreateBot.Execute(ctx, botSpecIn(provider, workdir))
	require.NoError(t, err)

	knowledgePost(knowledgeRouter(t, module), "/bots/bot/"+bot.ID()+"/knowledge/picker/create", url.Values{"parent": {dataDir}, "name": {"creada"}})

	assert.Empty(t, folders.created, "a folder inside the app data folder is never created")
}

// A file added twice is one row of the card: the stored source is the truth, and the latest ingest is its state.
func TestTheSourcesCardHasOneRowPerSource(t *testing.T) {
	ctx := context.Background()
	base := realTempDir(t)
	workdir := filepath.Join(base, "proyecto")
	file := writeKnowledgeFile(t, workdir, "notes.md", "alpha beta gamma")
	module, provider := knowledgeModule(t, filepath.Join(base, "iwf"), &recordingFolders{})
	bot, err := module.CreateBot.Execute(ctx, botSpecIn(provider, workdir))
	require.NoError(t, err)
	router := knowledgeRouter(t, module)
	card := "/bots/bot/" + bot.ID() + "/knowledge/sources"

	for range 2 {
		knowledgePost(router, "/bots/bot/"+bot.ID()+"/knowledge/picker/select", url.Values{"path": {file}})
		require.Eventually(t, func() bool {
			return !strings.Contains(knowledgeServe(router, http.MethodGet, card).Body.String(), `data-knowledge-state="running"`)
		}, 5*time.Second, 20*time.Millisecond, "the ingest should end")
	}

	body := knowledgeServe(router, http.MethodGet, card).Body.String()
	assert.Equal(t, 1, strings.Count(body, "data-knowledge-source>")+strings.Count(body, "data-knowledge-job "), "the file is one row, however many times it was added")
}
