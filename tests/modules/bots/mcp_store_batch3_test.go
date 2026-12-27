package bots_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// A server stored before the revision column existed gets a revision of its own when the migration runs, and the store reads it
// back: every existing server keeps working, with a revision its grants can be bound to.
func TestMCPRevisionBackfillGivesEachExistingServerItsOwnRevision(t *testing.T) {
	ctx := context.Background()
	handle, err := db.Open(ctx, filepath.Join(t.TempDir(), "core.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = handle.Close() })
	handle.SetMaxOpenConns(1)
	provider, err := db.NewMigrator(handle)
	require.NoError(t, err)
	_, err = provider.UpTo(ctx, 20261225160000)
	require.NoError(t, err)
	_, err = handle.ExecContext(ctx, `PRAGMA foreign_keys = OFF`)
	require.NoError(t, err)
	_, err = handle.ExecContext(ctx, `INSERT INTO bot_providers (id, name, kind, base_url, credential_kind, secret) VALUES ('oa', 'OpenAI', 'openai', 'https://api.example.test/v1', 'api_key', 'k'); INSERT INTO bots (id, name, chat_provider_id, chat_model, workdir) VALUES ('b1', 'Bot', 'oa', 'm', '/work')`)
	require.NoError(t, err)
	for _, id := range []string{"mcp_one", "mcp_two"} {
		_, err = handle.ExecContext(ctx, `INSERT INTO bot_mcp_servers (bot_id, id, name, kind, enabled, url) VALUES ('b1', ?, ?, 'remote', 1, 'https://mcp.example.com/mcp')`, id, id)
		require.NoError(t, err)
	}

	_, err = provider.Up(ctx)
	require.NoError(t, err)

	servers, err := persistence.NewMCPServers(handle).ListMCPServers(ctx, "b1")
	require.NoError(t, err)
	require.Len(t, servers, 2)
	assert.NotEmpty(t, servers[0].Revision())
	assert.NotEmpty(t, servers[1].Revision())
	assert.NotEqual(t, servers[0].Revision(), servers[1].Revision(), "each existing server gets a revision of its own")
}

// The environment of a local server reads back in one order, by name, whatever order it was saved in.
func TestMCPLocalEnvironmentReadsBackInOneOrder(t *testing.T) {
	store, ctx, _ := mcpSetup(t)
	server, err := models.NewMCPServer("mcp_env", "b1", models.MCPServerSpec{
		Name: "Env", Kind: models.MCPLocal, Enabled: true, Command: "env-server",
		Env: []models.MCPEnvVar{{Name: "ZETA", Value: "z-1"}, {Name: "ALPHA", Value: "a-1"}, {Name: "MID", Value: "m-1"}},
	})
	require.NoError(t, err)
	server, err = server.WithRevision("rev-env")
	require.NoError(t, err)
	require.NoError(t, store.InsertMCPServer(ctx, server))

	for range 5 {
		got, err := store.GetMCPServer(ctx, "b1", "mcp_env")
		require.NoError(t, err)
		names := make([]string, 0, len(got.Env()))
		for _, item := range got.Env() {
			names = append(names, item.Name)
		}
		assert.Equal(t, []string{"ALPHA", "MID", "ZETA"}, names)
	}
}
