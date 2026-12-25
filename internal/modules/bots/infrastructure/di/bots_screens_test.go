package di

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/modules/bots/presentation/state"
)

// The module registers the bots tabs at their paths: the list, one bot's detail, its memory and its skills, and the
// providers. Each has a title and renders its screen.
func TestModuleTabsRegisterTheBotScreens(t *testing.T) {
	module, err := NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)

	patterns := map[string]string{}
	for _, tab := range module.Tabs() {
		patterns[tab.Name] = tab.Pattern
	}
	assert.Equal(t, map[string]string{
		"bots-providers":   state.ProvidersPath,
		"bots-permissions": state.PermissionsPath,
		"bots-web":         state.WebPath,
		"bots":             state.BotsPath,
		"bot":              state.BotPattern,
		"bot-memory":       state.BotMemoryPattern,
		"bot-skills":       state.BotSkillsPattern,
		"bot-mcp":          state.BotMCPPattern,
		"bot-schedules":    state.BotSchedulesPattern,
		"bot-changes":      state.BotChangesPattern,
		"bot-chat":         state.BotChatPattern,
		"bot-chat-session": state.BotChatSessionPattern,
	}, patterns)

	ctx := context.Background()
	markers := map[string]string{
		"bots-providers":   "data-bots-providers",
		"bots-permissions": "data-bots-permissions",
		"bots-web":         "data-bots-web",
		"bots":             "data-bots-list",
		"bot":              "data-bot-detail",
		"bot-memory":       "data-bot-memory",
		"bot-skills":       "data-bot-skills",
		"bot-mcp":          "data-bot-mcp",
		"bot-schedules":    "data-bot-schedules",
		"bot-changes":      "data-bot-changes",
		"bot-chat":         "data-bot-chat",
		"bot-chat-session": "data-bot-chat",
	}
	for _, tab := range module.Tabs() {
		assert.NotEmpty(t, tab.Title(ctx, dock.Params{"id": "b1"}), "the tab %s has a title", tab.Name)
		var page bytes.Buffer
		require.NoError(t, tab.Render(ctx, dock.Params{"id": "b1"}).Render(ctx, &page))
		assert.Contains(t, page.String(), markers[tab.Name], "the tab %s renders its screen", tab.Name)
	}
}

// Routes mounts the provider endpoints on the router the app passes in: the editor answers, a save answers with the screen,
// and a delete of an unknown provider says so.
func TestModuleRoutesMountTheProviderEndpoints(t *testing.T) {
	module, err := NewModule(dbtest.New(t), t.TempDir(), nil)
	require.NoError(t, err)
	r := chi.NewRouter()
	module.Routes(r)

	editor := httptest.NewRecorder()
	r.ServeHTTP(editor, httptest.NewRequest(http.MethodGet, state.ProviderEditorURL(""), nil))
	require.Equal(t, http.StatusOK, editor.Code)
	assert.Contains(t, editor.Body.String(), "data-provider-editor")

	save := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, state.ProviderSavePath, strings.NewReader(url.Values{"name": {""}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.ServeHTTP(save, req)
	require.Equal(t, http.StatusOK, save.Code)
	assert.Contains(t, save.Body.String(), "the name is required", "a refused save is answered in the screen")

	deleted := httptest.NewRecorder()
	r.ServeHTTP(deleted, httptest.NewRequest(http.MethodPost, state.ProviderDeletePath("nope"), nil))
	require.Equal(t, http.StatusOK, deleted.Code)
	assert.Contains(t, deleted.Body.String(), "provider not found")
}
