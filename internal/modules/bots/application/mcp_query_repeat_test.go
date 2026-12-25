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

// Adding a value next to a repeated key whose value is kept hidden is allowed: the hidden one keeps its stored value, and the new one
// is what the user typed.
func TestAddingAValueNextToAKeptHiddenOneIsAllowed(t *testing.T) {
	ctx := context.Background()
	store := newFakeMCPStore("b1")
	spec := remoteSpec("Docs")
	spec.URL = "https://mcp.example.com/mcp?k=first"
	added, err := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", Spec: spec})
	require.NoError(t, err)
	edit := application.NewEditMCPServer(mcpDeps(store, &fakeMCPClient{}))

	after := remoteSpec("Docs")
	after.URL, after.Token = "https://mcp.example.com/mcp?k=redacted&k=second", ""
	_, err = edit.Execute(ctx, application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: after})

	require.NoError(t, err)
	stored, err := store.GetMCPServer(ctx, "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, "https://mcp.example.com/mcp?k=first&k=second", stored.URL(), "the hidden value keeps its stored value, the new one is added")
}

// A hidden value placed where no stored value has its position is ambiguous (a hidden value takes the stored value of its own
// position), so it is refused and the user types it again.
func TestAHiddenValueWithNoStoredPositionIsRefused(t *testing.T) {
	ctx := context.Background()
	store := newFakeMCPStore("b1")
	spec := remoteSpec("Docs")
	spec.URL = "https://mcp.example.com/mcp?k=first"
	added, err := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", Spec: spec})
	require.NoError(t, err)

	after := remoteSpec("Docs")
	after.URL, after.Token = "https://mcp.example.com/mcp?k=second&k=redacted", ""
	_, err = application.NewEditMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: after})

	require.ErrorIs(t, err, berrors.ErrInvalidMCPServer)
	stored, err := store.GetMCPServer(ctx, "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, "https://mcp.example.com/mcp?k=first", stored.URL(), "the stored URL is kept")
}

// A query segment with no '=' is a secret on its own: the screen never shows it, and an unchanged edit keeps it.
func TestBareQuerySegmentIsNotShownAndIsKept(t *testing.T) {
	ctx := context.Background()
	store := newFakeMCPStore("b1")
	spec := remoteSpec("Docs")
	spec.URL = "https://mcp.example.com/mcp?abc123secret"
	added, err := application.NewAddMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", Spec: spec})
	require.NoError(t, err)
	assert.NotContains(t, added.URL, "abc123secret", "the screen does not show the bare value in clear")

	same := remoteSpec("Docs")
	same.URL, same.Token = added.URL, ""
	_, err = application.NewEditMCPServer(mcpDeps(store, &fakeMCPClient{})).Execute(ctx, application.MCPServerInput{BotID: "b1", ID: added.ID, Spec: same})

	require.NoError(t, err)
	stored, err := store.GetMCPServer(ctx, "b1", added.ID)
	require.NoError(t, err)
	assert.Equal(t, "https://mcp.example.com/mcp?abc123secret", stored.URL(), "the stored bare value comes back on an unchanged edit")
}
