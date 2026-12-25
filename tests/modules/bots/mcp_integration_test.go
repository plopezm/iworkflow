package bots_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/mcp"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// mcpCalls records the tool calls a fake MCP server received.
type mcpCalls struct {
	mu    sync.Mutex
	names []string
}

func (c *mcpCalls) add(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.names = append(c.names, name)
}

func (c *mcpCalls) list() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string{}, c.names...)
}

// newMCPDocsServer serves a streamable HTTP MCP server with a search tool and a delete tool, and returns its address.
func newMCPDocsServer(t *testing.T) (string, *mcpCalls) {
	t.Helper()
	calls := &mcpCalls{}
	schema := json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`)
	handler := func(name string, text string) sdk.ToolHandler {
		return func(_ context.Context, _ *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			calls.add(name)
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}, nil
		}
	}
	newServer := func(*http.Request) *sdk.Server {
		server := sdk.NewServer(&sdk.Implementation{Name: "docs", Version: "1"}, nil)
		server.AddTool(&sdk.Tool{Name: "search", Description: "Search the docs", InputSchema: schema}, handler("search", "result for the query"))
		server.AddTool(&sdk.Tool{Name: "delete", Description: "Delete a page", InputSchema: schema}, handler("delete", "page deleted"))
		return server
	}
	srv := httptest.NewServer(sdk.NewStreamableHTTPHandler(newServer, nil))
	t.Cleanup(srv.Close)
	return srv.URL + "/mcp", calls
}

// The MCP server of a bot is one more integration behind the integrations tool: its reads run at once, its writes wait for the
// user's approval, and the token it was given never reaches the model.
func TestMCPServerIsAnIntegrationBehindTheIntegrationsTool(t *testing.T) {
	ctx := context.Background()
	repo, handle, _ := pinSetup(t)
	dir := t.TempDir()
	require.NoError(t, repo.SaveBot(ctx, pinBot(t, dir)))
	store := persistence.NewMCPServers(handle)

	url, calls := newMCPDocsServer(t)
	server, err := models.NewMCPServer("mcp_docs", "b1", models.MCPServerSpec{
		Name: "Docs", Kind: models.MCPRemote, Enabled: true, URL: url, Token: "tok-never-shown", ReadTools: []string{"search"},
	})
	require.NoError(t, err)
	server, err = server.WithRevision("rev-1")
	require.NoError(t, err)
	require.NoError(t, store.InsertMCPServer(ctx, server))

	f := newSchFixture(t, false)
	approvals := newItgApprovals()
	client := mcp.NewClient()
	locate := func(context.Context, string, string) (outbound.MCPRun, error) {
		return outbound.MCPRun{Folder: dir}, nil
	}
	uses, err := application.NewIntegrations(application.NewToolGate(approvals, f.notify))
	require.NoError(t, err)
	uses = uses.WithBotIntegrations(application.NewMCPIntegrations(store, client, locate))
	provider, err := tools.NewIntegrationTools(uses)
	require.NoError(t, err)
	bot, err := models.NewBot("b1", models.BotSpec{
		Name: "b1", Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: dir, Toolsets: []models.Toolset{models.ToolIntegrations},
	})
	require.NoError(t, err)
	tool := application.NewToolRegistry(provider).For(ctx, bot)[0]

	listing, err := callTool(t, tool, map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Contains(t, listing, "integration mcp_docs (Docs)")
	assert.Contains(t, listing, "search [read]")
	assert.Contains(t, listing, "delete [write]")
	assert.NotContains(t, listing, "tok-never-shown")

	out, err := callTool(t, tool, itgRunArgs("mcp_docs", "search", map[string]any{"q": "hello"}))
	require.NoError(t, err)
	assert.Contains(t, out, "result for the query")
	assert.Equal(t, []string{"search"}, calls.list(), "a read runs at once")

	_, err = callTool(t, tool, itgRunArgs("mcp_docs", "delete", map[string]any{"q": "old"}))
	id := itgPending(t, err)
	assert.Equal(t, []string{"search"}, calls.list(), "a write waits for the user")

	approvals.allowOnce(t, id)
	out, err = callTool(t, tool, itgRunArgs("mcp_docs", "delete", map[string]any{"q": "old"}))
	require.NoError(t, err)
	assert.Contains(t, out, "page deleted")
	assert.Equal(t, []string{"search", "delete"}, calls.list())
	assert.NotContains(t, out, "tok-never-shown")
}
