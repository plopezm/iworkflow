package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// Removing one of two repeated query keys is refused: the shown key left in place would take the stored value of the removed one,
// so the server would get a value the user took away.
func TestRemovingOneOfTwoRepeatedQueryKeysIsRefused(t *testing.T) {
	ctx := context.Background()
	store := newFakeMCPStore("b1")
	spec := remoteSpec("Docs")
	spec.URL = "https://mcp.example.com/mcp?k=first&k=second"
	added, err := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", Spec: spec})
	require.NoError(t, err)
	edit := application.NewEditMCPServer(mcpDeps(store, &fakeMCPClient{}))

	removed := remoteSpec("Docs")
	removed.URL, removed.Token = "https://mcp.example.com/mcp?k=redacted", ""
	_, err = edit.Execute(ctx, application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: removed})

	require.ErrorIs(t, err, berrors.ErrInvalidMCPServer)
	stored, err := store.GetMCPServer(ctx, "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, spec.URL, stored.URL(), "the stored URL is kept")
}
