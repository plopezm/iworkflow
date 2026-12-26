package bots_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// A local server whose command was stored as a relative path (before the rule that refuses it) does not break the listing of the
// bot: every server is listed, so the user can see the one that needs a fix or a removal. Its command is kept as stored.
func TestStoredRelativeCommandDoesNotBreakListingOrLoading(t *testing.T) {
	repo, handle, ctx := pinSetup(t)
	require.NoError(t, repo.SaveBot(ctx, pinBot(t, t.TempDir())))
	store := persistence.NewMCPServers(handle)
	require.NoError(t, store.InsertMCPServer(ctx, mcpLocal(t, "mcp_files")))
	require.NoError(t, store.InsertMCPServer(ctx, mcpLocal(t, "mcp_stored")))
	_, err := handle.ExecContext(ctx, `UPDATE bot_mcp_servers SET command = './bin/server' WHERE id = 'mcp_stored'`)
	require.NoError(t, err)

	servers, err := store.ListMCPServers(ctx, "b1")
	require.NoError(t, err, "a stored relative command does not fail the whole list")
	require.Len(t, servers, 2)

	stored, err := store.GetMCPServer(ctx, "b1", "mcp_stored")
	require.NoError(t, err, "the server with the stored relative command loads")
	assert.Equal(t, "./bin/server", stored.Command(), "the command is kept as it was stored")
}
