package tools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
)

// TestBotWorkspaceGrantsMarkTheWorkspacesOfTheBotDirectory: a workspace that is the bot's directory, or lies inside it, is marked
// Inside, so the run prompt can give it full access. The bot's directory is judged by its real path, the way the guard judges it,
// so a directory reached through a link is still the same one. A workspace outside it, or one that only holds it, is not marked.
func TestBotWorkspaceGrantsMarkTheWorkspacesOfTheBotDirectory(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	realBot := filepath.Join(base, "bot-real")
	shared := filepath.Join(realBot, "shared")
	other := filepath.Join(base, "other")
	require.NoError(t, os.MkdirAll(shared, 0o755))
	require.NoError(t, os.MkdirAll(other, 0o755))
	link := filepath.Join(base, "bot-link")
	require.NoError(t, os.Symlink(realBot, link))

	grants := &grantedList{
		{WorkspaceID: "same", Name: "Same", Path: realBot, Write: false},
		{WorkspaceID: "inside", Name: "Inside", Path: shared, Write: false},
		{WorkspaceID: "outside", Name: "Outside", Path: other, Write: true},
		{WorkspaceID: "holds", Name: "Holds", Path: base, Write: false},
	}
	wrapped := NewBotWorkspaceGrants(grants, func(context.Context, string) (string, error) { return link, nil })

	got, err := wrapped.Granted(context.Background(), "b1")

	require.NoError(t, err)
	byID := map[string]models.GrantedWorkspace{}
	for _, workspace := range got {
		byID[workspace.WorkspaceID] = workspace
	}
	require.Len(t, byID, 4)
	assert.True(t, byID["same"].Inside, "a workspace that is the bot directory is inside it")
	assert.True(t, byID["inside"].Inside, "a workspace inside the bot directory is inside it")
	assert.False(t, byID["outside"].Inside, "a workspace outside the bot directory is not")
	assert.False(t, byID["holds"].Inside, "a workspace that only holds the bot directory is not inside it")
	assert.Equal(t, shared, byID["inside"].Path, "the other fields pass through")
	assert.True(t, byID["outside"].Write, "the write flag passes through")
}

// TestBotWorkspaceGrantsFailWhenTheDirectoryIsUnknown: without the bot's directory the workspaces cannot be judged, so the listing
// fails instead of marking them all outside.
func TestBotWorkspaceGrantsFailWhenTheDirectoryIsUnknown(t *testing.T) {
	grants := &grantedList{{WorkspaceID: "ws", Name: "WS", Path: "/home/u/ws"}}
	wrapped := NewBotWorkspaceGrants(grants, func(context.Context, string) (string, error) { return "", errors.New("no bot") })

	_, err := wrapped.Granted(context.Background(), "b1")

	require.Error(t, err)
}
