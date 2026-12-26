package bots_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// mcpRemote is a stored remote server of bot b1, with a token and a read tool.
func mcpRemote(t *testing.T, id string) models.MCPServer {
	t.Helper()
	server, err := models.NewMCPServer(id, "b1", models.MCPServerSpec{
		Name: "Docs", Kind: models.MCPRemote, Enabled: true, URL: "https://mcp.example.com/mcp",
		Token: "tok-123", ReadTools: []string{"search"},
	})
	require.NoError(t, err)
	server, err = server.WithRevision("rev-1")
	require.NoError(t, err)
	return server
}

// mcpLocal is a stored local server of bot b1, with arguments and one environment value.
func mcpLocal(t *testing.T, id string) models.MCPServer {
	t.Helper()
	server, err := models.NewMCPServer(id, "b1", models.MCPServerSpec{
		Name: "Files", Kind: models.MCPLocal, Enabled: false, Command: "fs-server", Args: []string{"--root", "docs"},
		Env: []models.MCPEnvVar{{Name: "API_KEY", Value: "env-456"}},
	})
	require.NoError(t, err)
	server, err = server.WithRevision("rev-2")
	require.NoError(t, err)
	return server
}

// mcpSetup is a migrated database with bot b1 and the MCP store.
func mcpSetup(t *testing.T) (*persistence.MCPServers, context.Context, *persistence.Repository) {
	t.Helper()
	repo, handle, ctx := pinSetup(t)
	require.NoError(t, repo.SaveBot(ctx, pinBot(t, t.TempDir())))
	return persistence.NewMCPServers(handle), ctx, repo
}

func TestMCPServersRoundTripTheDefinitionAndItsSecrets(t *testing.T) {
	store, ctx, _ := mcpSetup(t)
	remote := mcpRemote(t, "mcp_docs")
	local := mcpLocal(t, "mcp_files")
	require.NoError(t, store.InsertMCPServer(ctx, remote))
	require.NoError(t, store.InsertMCPServer(ctx, local))

	servers, err := store.ListMCPServers(ctx, "b1")
	require.NoError(t, err)
	require.Len(t, servers, 2)
	byID := map[string]models.MCPServer{}
	for _, server := range servers {
		byID[server.ID()] = server
	}
	got := byID["mcp_docs"]
	assert.Equal(t, models.MCPRemote, got.Kind())
	assert.True(t, got.Enabled())
	assert.Equal(t, "https://mcp.example.com/mcp", got.URL())
	assert.Equal(t, "tok-123", got.Token())
	assert.Equal(t, "Authorization", got.AuthHeader())
	assert.Equal(t, []string{"search"}, got.ReadTools())

	gotLocal := byID["mcp_files"]
	assert.False(t, gotLocal.Enabled())
	assert.Equal(t, "fs-server", gotLocal.Command())
	assert.Equal(t, []string{"--root", "docs"}, gotLocal.Args())
	assert.Equal(t, []models.MCPEnvVar{{Name: "API_KEY", Value: "env-456"}}, gotLocal.Env())
}

func TestMCPServerUpdateReplacesTheDefinition(t *testing.T) {
	store, ctx, _ := mcpSetup(t)
	require.NoError(t, store.InsertMCPServer(ctx, mcpRemote(t, "mcp_docs")))

	moved, err := models.NewMCPServer("mcp_docs", "b1", models.MCPServerSpec{
		Name: "Docs v2", Kind: models.MCPRemote, Enabled: true, URL: "https://other.example.com/mcp",
	})
	require.NoError(t, err)
	moved, err = moved.WithRevision("rev-3")
	require.NoError(t, err)
	require.NoError(t, store.UpdateMCPServer(ctx, moved))

	got, err := store.GetMCPServer(ctx, "b1", "mcp_docs")
	require.NoError(t, err)
	assert.Equal(t, "Docs v2", got.Name())
	assert.Equal(t, "https://other.example.com/mcp", got.URL())
	assert.False(t, got.HasToken(), "an update without a token stores none")
	assert.Empty(t, got.ReadTools())

	unknown, err := models.NewMCPServer("mcp_nope", "b1", models.MCPServerSpec{
		Name: "Nope", Kind: models.MCPRemote, Enabled: true, URL: "https://x.example.com/mcp",
	})
	require.NoError(t, err)
	unknown, err = unknown.WithRevision("rev-4")
	require.NoError(t, err)
	assert.ErrorIs(t, store.UpdateMCPServer(ctx, unknown), berrors.ErrMCPServerNotFound)
}

func TestMCPServerInsertForAnUnknownBotChangesNothing(t *testing.T) {
	store, ctx, _ := mcpSetup(t)
	stray, err := models.NewMCPServer("mcp_docs", "ghost", models.MCPServerSpec{
		Name: "Docs", Kind: models.MCPRemote, Enabled: true, URL: "https://mcp.example.com/mcp",
	})
	require.NoError(t, err)
	stray, err = stray.WithRevision("rev-5")
	require.NoError(t, err)
	assert.ErrorIs(t, store.InsertMCPServer(ctx, stray), berrors.ErrBotNotFound)

	servers, err := store.ListMCPServers(ctx, "ghost")
	require.NoError(t, err)
	assert.Empty(t, servers)
}

func TestMCPServerDeleteAndGetOfAnUnknownServerAreNotFound(t *testing.T) {
	store, ctx, _ := mcpSetup(t)
	require.NoError(t, store.InsertMCPServer(ctx, mcpRemote(t, "mcp_docs")))

	require.NoError(t, store.DeleteMCPServer(ctx, "b1", "mcp_docs"))
	assert.ErrorIs(t, store.DeleteMCPServer(ctx, "b1", "mcp_docs"), berrors.ErrMCPServerNotFound)
	_, err := store.GetMCPServer(ctx, "b1", "mcp_docs")
	assert.ErrorIs(t, err, berrors.ErrMCPServerNotFound)
}

func TestMCPServerIDIsUniquePerBot(t *testing.T) {
	store, ctx, _ := mcpSetup(t)
	require.NoError(t, store.InsertMCPServer(ctx, mcpRemote(t, "mcp_docs")))
	assert.Error(t, store.InsertMCPServer(ctx, mcpRemote(t, "mcp_docs")))
}

func TestDeletingTheBotRemovesItsMCPServers(t *testing.T) {
	store, ctx, repo := mcpSetup(t)
	require.NoError(t, store.InsertMCPServer(ctx, mcpRemote(t, "mcp_docs")))

	require.NoError(t, repo.DeleteBot(ctx, "b1"))
	servers, err := store.ListMCPServers(ctx, "b1")
	require.NoError(t, err)
	assert.Empty(t, servers)
}
