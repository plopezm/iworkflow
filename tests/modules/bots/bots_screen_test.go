package bots_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/presentation/state"
)

func TestBotsListShowsEveryBotWithItsModel(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	env.addBot(t, "b2", "Beta", "/srv/beta", true)

	page := env.render(t, env.handlers.BotsPage(context.Background()))
	assert.Contains(t, page, "Alpha")
	assert.Contains(t, page, "Beta")
	assert.Contains(t, page, "Local · llama3", "the list names the chat provider and its model")
	assert.Contains(t, page, "Paused", "a paused bot is marked")
	assert.Contains(t, page, state.BotURL("b1"), "each bot links to its detail page")
}

func TestNewBotEditorOffersEveryField(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")

	rec := env.do(t, http.MethodGet, state.BotEditorPath, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	for _, field := range []string{
		`name="name"`, `name="system_prompt"`, `name="chat_provider"`, `name="chat_model"`, `name="effort"`,
		`name="embedding_provider"`, `name="workdir"`, `name="toolsets"`, `name="status"`,
	} {
		assert.Contains(t, rec.Body.String(), field)
	}
	assert.Contains(t, rec.Body.String(), `value="session_search"`, "every toolset is offered")
	assert.NotContains(t, rec.Body.String(), `name="embedding_model"`, "with no embeddings provider (Ninguno) no embeddings model is asked")
}

func TestCreateBotStoresTheFormAndSaysSo(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")

	rec := env.do(t, http.MethodPost, state.BotSavePath, url.Values{
		"name": {"Support"}, "system_prompt": {"Answer briefly."}, "chat_provider": {"p1"}, "chat_model": {"llama3"},
		"effort": {"high"}, "embedding_provider": {""}, "embedding_model": {""}, "workdir": {"/srv/support"},
		"toolsets": {"memory", "fs", "memory"}, "status": {"paused"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Bot created.")

	bots, err := env.repo.ListBots(context.Background())
	require.NoError(t, err)
	require.Len(t, bots, 1)
	bot := bots[0]
	assert.Equal(t, "Support", bot.Name())
	assert.Equal(t, "Answer briefly.", bot.SystemPrompt())
	assert.Equal(t, models.ModelRef{ProviderID: "p1", Model: "llama3"}, bot.Chat())
	assert.Equal(t, models.EffortHigh, bot.Effort())
	assert.Equal(t, "/srv/support", bot.Workdir())
	assert.Equal(t, []models.Toolset{models.ToolFS, models.ToolMemory}, bot.Toolsets(), "toolsets are deduplicated and sorted")
	assert.True(t, bot.Paused())
}

func TestCreateBotShowsTheDirectoryRefusalAndKeepsWhatWasTyped(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")

	rec := env.do(t, http.MethodPost, state.BotSavePath, url.Values{
		"name": {"Typed Name"}, "system_prompt": {"Keep this prompt"}, "chat_provider": {"p1"}, "chat_model": {"llama3"},
		"workdir": {"relative/dir"}, "toolsets": {"memory"}, "status": {"active"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "the directory must be an absolute path", "the use case's refusal is what the form surfaces")
	assert.Contains(t, body, `value="Typed Name"`)
	assert.Contains(t, body, "Keep this prompt")
	assert.Contains(t, body, `value="relative/dir"`)
	assert.Contains(t, body, `value="memory" checked`, "the toolset the user chose stays checked")

	bots, err := env.repo.ListBots(context.Background())
	require.NoError(t, err)
	assert.Empty(t, bots, "a refused bot is not stored")
}

func TestUpdateBotShowsTheDirectoryRefusalAndStoresNothing(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotSaveURL("b1"), url.Values{
		"name": {"Renamed"}, "chat_provider": {"p1"}, "chat_model": {"llama3"}, "workdir": {"../escape"}, "status": {"active"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "the directory must be an absolute path")
	assert.Contains(t, rec.Body.String(), `value="Renamed"`, "the typed name is kept in the editor")

	stored, err := env.repo.GetBot(context.Background(), "b1")
	require.NoError(t, err)
	assert.Equal(t, "Alpha", stored.Name())
	assert.Equal(t, "/srv/alpha", stored.Workdir())
}

func TestUpdateBotStoresTheEdit(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotSaveURL("b1"), url.Values{
		"name": {"Renamed"}, "chat_provider": {"p1"}, "chat_model": {"qwen"}, "workdir": {"/srv/renamed"}, "status": {"paused"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Bot saved.")

	stored, err := env.repo.GetBot(context.Background(), "b1")
	require.NoError(t, err)
	assert.Equal(t, "Renamed", stored.Name())
	assert.Equal(t, "qwen", stored.Chat().Model)
	assert.Equal(t, "/srv/renamed", stored.Workdir())
	assert.True(t, stored.Paused())
}

func TestEditorOfAStoredBotSelectsItsValues(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodGet, state.BotEditorURL("b1"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `value="Alpha"`)
	assert.Contains(t, body, `value="/srv/alpha"`)
	assert.Contains(t, body, `value="p1" selected`, "the chat provider is preselected")
	assert.Contains(t, body, `value="memory" checked`, "the enabled toolset is checked")
}

func TestSettingsTabShowsTheBotAndLinksItsKnowledgeTab(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	page := env.render(t, env.handlers.BotTabPage(context.Background(), "b1", state.BotTabSettings, ""))
	assert.Contains(t, page, "Alpha")
	assert.Contains(t, page, "/srv/alpha")
	assert.Contains(t, page, "Be brief.")
	assert.Contains(t, page, state.BotTabURL("b1", state.BotTabKnowledge), "the memory and the skills are the knowledge tab")
	assert.Contains(t, page, "Delete this bot?", "the delete asks for confirmation")
}

func TestDetailOfAMissingBotSaysSo(t *testing.T) {
	env := newScreenEnv(t, nil)
	page := env.render(t, env.handlers.BotTabPage(context.Background(), "nope", state.BotTabSettings, ""))
	assert.Contains(t, page, "This bot does not exist.")
}

func TestDeleteBotRemovesTheBotAndItsMemoryFile(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	store, err := env.stores.Open(context.Background(), "b1")
	require.NoError(t, err)
	require.NoError(t, store.Close())
	require.FileExists(t, filepath.Join(env.dir, "b1.db"))

	rec := env.do(t, http.MethodPost, state.BotDeleteURL("b1"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Bot deleted.")

	_, err = env.repo.GetBot(context.Background(), "b1")
	require.ErrorIs(t, err, berrors.ErrBotNotFound)
	_, statErr := os.Stat(filepath.Join(env.dir, "b1.db"))
	assert.True(t, os.IsNotExist(statErr), "deleting the bot removes its memory file")
}

func TestDeleteOfAMissingBotSaysSo(t *testing.T) {
	env := newScreenEnv(t, nil)
	rec := env.do(t, http.MethodPost, state.BotDeleteURL("nope"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), berrors.ErrBotNotFound.Error(), "the refusal is shown")
	assert.Contains(t, rec.Body.String(), "This bot does not exist.", "the screen says the bot is missing")
	assert.NotContains(t, rec.Body.String(), "Bot deleted.", "nothing is reported as deleted")
}

func TestCrossSiteWriteNeverReachesTheBotScreens(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	rec := env.do(t, http.MethodPost, state.BotSavePath, url.Values{
		"name": {"Evil"}, "chat_provider": {"p1"}, "chat_model": {"m"}, "workdir": {"/srv/evil"},
	}, "Origin", "https://evil.example")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	bots, err := env.repo.ListBots(context.Background())
	require.NoError(t, err)
	assert.Empty(t, bots, "the cross-site write stores nothing")
}

// A refused save whose workspace boxes cannot be read shows the failure and no editor: an editor without its boxes would send an
// empty assignment on resubmit, and that would clear the bot's workspaces.
func TestRefusedSaveWhoseWorkspacesCannotBeReadShowsNoEditor(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	env.catalog.fail = errors.New("the workspace registry is unreadable")

	rec := env.do(t, http.MethodPost, state.BotSaveURL("b1"), url.Values{
		"name": {"Renamed"}, "chat_provider": {"p1"}, "chat_model": {"qwen"}, "workdir": {"../escape"}, "status": {"active"},
	})
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "the directory must be an absolute path", "the refusal is shown")
	assert.NotContains(t, body, `data-bot-editor`, "no editor is shown when its workspace boxes cannot be read")
	assert.NotContains(t, body, "Edit bot", "the editor title is not shown either")
	stored, err := env.repo.GetBot(context.Background(), "b1")
	require.NoError(t, err)
	assert.Equal(t, "Alpha", stored.Name(), "the refused save stores nothing")
}
