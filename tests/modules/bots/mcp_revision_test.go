package bots_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func TestMCPServerRevisionIsStoredAndReadBack(t *testing.T) {
	store, ctx, _ := mcpSetup(t)
	server, err := mcpRemote(t, "mcp_docs").WithRevision("rev-stored-1")
	require.NoError(t, err)
	require.NoError(t, store.InsertMCPServer(ctx, server))

	got, err := store.GetMCPServer(ctx, "b1", "mcp_docs")
	require.NoError(t, err)
	assert.Equal(t, "rev-stored-1", got.Revision())
	assert.Equal(t, server.Fingerprint(), got.Fingerprint(), "a server read back has the identity it was saved with")

	next, err := got.WithRevision("rev-stored-2")
	require.NoError(t, err)
	require.NoError(t, store.UpdateMCPServer(ctx, next))
	updated, err := store.GetMCPServer(ctx, "b1", "mcp_docs")
	require.NoError(t, err)
	assert.Equal(t, "rev-stored-2", updated.Revision())
	assert.NotEqual(t, server.Fingerprint(), updated.Fingerprint(), "a saved new revision ends the grants on the old identity")
}

// screenRevisions gives each new revision the next number, so every saved definition of a screen server is a new one.
type screenRevisions struct{ n int }

// NewID returns the next revision.
func (s *screenRevisions) NewID() string {
	s.n++
	return fmt.Sprintf("screen-rev-%d", s.n)
}

func TestMCPServerWithoutARevisionIsNotStored(t *testing.T) {
	store, ctx, _ := mcpSetup(t)
	server, err := models.NewMCPServer("mcp_docs", "b1", models.MCPServerSpec{
		Name: "Docs", Kind: models.MCPRemote, Enabled: true, URL: "https://mcp.example.com/mcp",
	})
	require.NoError(t, err)
	require.Empty(t, server.Revision(), "a definition made by NewMCPServer alone has no revision")

	err = store.InsertMCPServer(ctx, server)
	require.ErrorIs(t, err, berrors.ErrInvalidMCPServer, "a server is stored only with the revision its grants are bound to")
	_, err = store.GetMCPServer(ctx, "b1", "mcp_docs")
	require.ErrorIs(t, err, berrors.ErrMCPServerNotFound, "a refused server is not stored at all")
}
