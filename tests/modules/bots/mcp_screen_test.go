package bots_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/presentation/state"
)

// Values the screen tests put in the stored servers and then check are never shown.
const (
	screenToken    = "tok-screen-123"
	screenQuery    = "sek-query-789"
	screenEnvValue = "env-value-456"
)

// addScreenRemote stores a remote server of bot b1 with a query in its URL and a token, and returns its id.
func addScreenRemote(t *testing.T, env screenEnv) string {
	t.Helper()
	view, err := application.NewAddMCPServer(env.mcp).Execute(context.Background(), application.MCPServerInput{
		BotID: "b1", Spec: models.MCPServerSpec{
			Name: "Docs", Kind: models.MCPRemote, Enabled: true, URL: "https://mcp.example.com/mcp?api_key=" + screenQuery,
			Token: screenToken,
		},
	})
	require.NoError(t, err)
	return view.ID
}

// addScreenLocal stores a confirmed local server of bot b1 with one environment value, and returns its id.
func addScreenLocal(t *testing.T, env screenEnv) string {
	t.Helper()
	view, err := application.NewAddMCPServer(env.mcp).Execute(context.Background(), application.MCPServerInput{
		BotID: "b1", ConfirmLocal: true, Spec: models.MCPServerSpec{
			Name: "Files", Kind: models.MCPLocal, Enabled: true, Command: "fs-server", Args: []string{"--root", "docs"},
			Env: []models.MCPEnvVar{{Name: "API_KEY", Value: screenEnvValue}},
		},
	})
	require.NoError(t, err)
	return view.ID
}

// storedMCP reads a server with its secrets, as the client adapter does.
func storedMCP(t *testing.T, env screenEnv, id string) models.MCPServer {
	t.Helper()
	server, err := persistence.NewMCPServers(env.db).GetMCPServer(context.Background(), "b1", id)
	require.NoError(t, err)
	return server
}

// mcpForm is the editor's form for a server, the fields the browser sends.
func mcpForm(values url.Values) url.Values {
	if values.Get("enabled") == "" {
		values.Set("enabled", "on")
	}
	return values
}

func TestMCPScreenShowsServersWithoutTheirSecrets(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	addScreenRemote(t, env)
	addScreenLocal(t, env)

	rec := env.do(t, http.MethodGet, state.BotMCPScreenURL("b1"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "https://mcp.example.com/mcp?api_key=redacted", "the URL is shown with its query value redacted")
	assert.NotContains(t, body, screenQuery, "a query value is never shown")
	assert.NotContains(t, body, screenToken, "a token is never shown")
	assert.NotContains(t, body, screenEnvValue, "an environment value is never shown")
	assert.Contains(t, body, "Token stored", "the screen says a token is stored")
	assert.Contains(t, body, "fs-server --root docs", "a local command is shown in full")
	assert.Contains(t, body, "API_KEY", "the names of the environment are shown")
}

func TestMCPScreenFlagsTheIntegrationsToolsetWhenItIsOff(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	off := env.render(t, env.handlers.MCPPage(context.Background(), "b1"))
	assert.Contains(t, off, "The Integrations toolset is off", "the bot does not get its servers while the toolset is off")

	bot, err := models.NewBot("b2", models.BotSpec{
		Name: "Beta", Chat: models.ModelRef{ProviderID: "p1", Model: "llama3"}, Workdir: "/srv/beta",
		Toolsets: []models.Toolset{models.ToolIntegrations},
	})
	require.NoError(t, err)
	require.NoError(t, env.repo.SaveBot(context.Background(), bot))
	on := env.render(t, env.handlers.MCPPage(context.Background(), "b2"))
	assert.NotContains(t, on, "The Integrations toolset is off")
}

func TestMCPTabIsLinkedFromTheBotPage(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	page := env.render(t, env.handlers.BotTabPage(context.Background(), "b1", state.BotTabSettings, ""))
	assert.Contains(t, page, state.BotTabURL("b1", state.BotTabConnections))
	assert.Contains(t, page, "Connections", "the bot page names the tab")
}

func TestAddRemoteServerThroughTheScreenStoresItAndSwapsWithMorph(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotMCPSaveURL("b1"), mcpForm(url.Values{
		"name": {"Docs"}, "kind": {"remote"}, "url": {"https://mcp.example.com/mcp"}, "token": {screenToken},
	}))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "MCP server saved.")
	assert.Contains(t, rec.Body.String(), `hx-swap="morph:outerHTML"`, "the screen swaps its host with morph")

	views, err := application.NewListMCPServers(env.mcp).Execute(context.Background(), "b1")
	require.NoError(t, err)
	require.Len(t, views, 1)
	assert.Equal(t, "Docs", views[0].Name)
	assert.True(t, storedMCP(t, env, views[0].ID).HasToken())
}

func TestAddLocalServerNeedsTheConfirmationControl(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	form := url.Values{"name": {"Files"}, "kind": {"local"}, "command": {"fs-server"}, "args": {"--root\ndocs"}}

	refused := env.do(t, http.MethodPost, state.BotMCPSaveURL("b1"), mcpForm(form))
	assert.Contains(t, refused.Body.String(), "confirm it to save the server", "an unconfirmed local command is refused")
	views, err := application.NewListMCPServers(env.mcp).Execute(context.Background(), "b1")
	require.NoError(t, err)
	assert.Empty(t, views, "nothing is stored for a refused command")

	form.Set("confirm_local", "on")
	saved := env.do(t, http.MethodPost, state.BotMCPSaveURL("b1"), mcpForm(form))
	assert.Contains(t, saved.Body.String(), "MCP server saved.")
}

func TestEditKeepsTheStoredTokenWhenTheFormLeavesItEmpty(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	id := addScreenRemote(t, env)
	shown, err := application.NewListMCPServers(env.mcp).Execute(context.Background(), "b1")
	require.NoError(t, err)

	rec := env.do(t, http.MethodPost, state.BotMCPSaveURL("b1"), mcpForm(url.Values{
		"id": {id}, "name": {"Docs renamed"}, "kind": {"remote"}, "url": {shown[0].URL}, "token": {""},
	}))
	assert.Contains(t, rec.Body.String(), "MCP server saved.")
	stored := storedMCP(t, env, id)
	assert.Equal(t, screenToken, stored.Token(), "an empty token field keeps the stored token")
	assert.Equal(t, "https://mcp.example.com/mcp?api_key="+screenQuery, stored.URL(), "the shown URL keeps the stored query")
}

func TestEditRefusesANewAddressUntilTheTokenIsGiven(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	id := addScreenRemote(t, env)

	rec := env.do(t, http.MethodPost, state.BotMCPSaveURL("b1"), mcpForm(url.Values{
		"id": {id}, "name": {"Docs"}, "kind": {"remote"}, "url": {"https://other.example.com/mcp"}, "token": {""},
	}))
	assert.Contains(t, rec.Body.String(), "give the token again or clear it")
	assert.Equal(t, "https://mcp.example.com/mcp?api_key="+screenQuery, storedMCP(t, env, id).URL(), "a refused edit changes nothing")
}

func TestEditorNeverFillsInAStoredSecret(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	id := addScreenLocal(t, env)

	rec := env.do(t, http.MethodGet, state.BotMCPEditorURL("b1", id), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.NotContains(t, body, screenEnvValue, "the environment value is not filled in")
	assert.Contains(t, body, "API_KEY=", "the name stays, with no value")
	assert.Contains(t, body, "fs-server --root docs", "the stored command is shown in full before a change")
	assert.Contains(t, body, `name="confirm_local"`, "a change of the command needs the confirmation control")
}

func TestDeleteRemovesTheServerFromTheScreen(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	id := addScreenRemote(t, env)

	rec := env.do(t, http.MethodPost, state.BotMCPDeleteURL("b1", id), nil)
	assert.Contains(t, rec.Body.String(), "MCP server removed.")
	views, err := application.NewListMCPServers(env.mcp).Execute(context.Background(), "b1")
	require.NoError(t, err)
	assert.Empty(t, views)
}

func TestTestConnectionListsTheToolsWithTheirAccess(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	addr, _ := newMCPDocsServer(t)
	view, err := application.NewAddMCPServer(env.mcp).Execute(context.Background(), application.MCPServerInput{
		BotID: "b1", Spec: models.MCPServerSpec{Name: "Docs", Kind: models.MCPRemote, Enabled: true, URL: addr, ReadTools: []string{"search"}},
	})
	require.NoError(t, err)

	rec := env.do(t, http.MethodPost, state.BotMCPTestURL("b1", view.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "search", "the tool the server offers is listed")
	assert.Contains(t, body, "delete", "every tool is listed")
	assert.Contains(t, body, `value="search" checked`, "a read tool is marked as read")
	assert.NotContains(t, body, `value="delete" checked`, "a write tool is not marked")
}

func TestSavingReadMarksMarksTheToolAsRead(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	addr, _ := newMCPDocsServer(t)
	view, err := application.NewAddMCPServer(env.mcp).Execute(context.Background(), application.MCPServerInput{
		BotID: "b1", Spec: models.MCPServerSpec{Name: "Docs", Kind: models.MCPRemote, Enabled: true, URL: addr},
	})
	require.NoError(t, err)

	rec := env.do(t, http.MethodPost, state.BotMCPReadsURL("b1", view.ID), url.Values{"read_tool": {"delete"}})
	assert.Contains(t, rec.Body.String(), "Read marks saved.")
	assert.Equal(t, []string{"delete"}, storedMCP(t, env, view.ID).ReadTools())
}

// Every fragment of the screen swaps its host with morph: the list, the editor and the test panel, each action of them included.
func TestEveryMCPFragmentSwapsWithMorph(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	id := addScreenRemote(t, env)
	// The test fragment reaches a local MCP server, so the test never dials the network.
	addr, _ := newMCPDocsServer(t)
	local, err := application.NewAddMCPServer(env.mcp).Execute(context.Background(), application.MCPServerInput{
		BotID: "b1", Spec: models.MCPServerSpec{Name: "Local docs", Kind: models.MCPRemote, Enabled: true, URL: addr},
	})
	require.NoError(t, err)

	fragments := map[string]string{
		"list":   env.do(t, http.MethodGet, state.BotMCPScreenURL("b1"), nil).Body.String(),
		"editor": env.do(t, http.MethodGet, state.BotMCPEditorURL("b1", id), nil).Body.String(),
		"test":   env.do(t, http.MethodPost, state.BotMCPTestURL("b1", local.ID), nil).Body.String(),
	}
	for name, body := range fragments {
		actions := strings.Count(body, "hx-get=") + strings.Count(body, "hx-post=")
		require.Positive(t, actions, name)
		assert.Equal(t, actions, strings.Count(body, `hx-swap="morph:outerHTML"`), "%s: each action replaces its host with morph", name)
	}
}
