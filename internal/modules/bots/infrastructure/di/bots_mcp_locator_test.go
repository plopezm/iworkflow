package di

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

// fixedGrants is the workspace grants of a bot, the same list for every bot.
type fixedGrants []models.GrantedWorkspace

// Granted returns the list.
func (g fixedGrants) Granted(context.Context, string) ([]models.GrantedWorkspace, error) {
	return g, nil
}

// realDirOf is a new temporary directory with its links resolved.
func realDirOf(t *testing.T) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return real
}

func TestMCPLocatorGivesEachLocalServerItsOwnFolderUnderTheDataFolder(t *testing.T) {
	data := realDirOf(t)
	bot := realDirOf(t)
	writable := realDirOf(t)
	readOnly := realDirOf(t)
	roots := func(context.Context, string) (string, error) { return bot, nil }
	grants := fixedGrants{
		{WorkspaceID: "w1", Name: "src", Path: writable, Write: true},
		{WorkspaceID: "w2", Name: "docs", Path: readOnly, Write: false},
	}

	run, err := newMCPLocator(data, roots, grants)(context.Background(), "b1", "mcp_docs")
	require.NoError(t, err)

	assert.Equal(t, filepath.Join(data, "mcp-servers", "b1", "mcp_docs"), run.Folder)
	info, err := os.Stat(run.Folder)
	require.NoError(t, err)
	assert.True(t, info.IsDir())
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm(), "only the app reads and writes a server's folder")
	assert.Contains(t, run.Refused, bot, "the bot's directory is never a server's directory or a source of its command")
	assert.Contains(t, run.Refused, writable, "a workspace the bot can write is never a source of a command")
	assert.NotContains(t, run.Refused, readOnly, "a read-only workspace cannot be written by the bot")
}

func TestMCPLocatorRefusesAServerWhenTheBotDirectoryIsNotUsable(t *testing.T) {
	roots := func(context.Context, string) (string, error) {
		return "", errors.New("the bot's directory changed since the bot was saved")
	}

	_, err := newMCPLocator(realDirOf(t), roots, fixedGrants{})(context.Background(), "b1", "mcp_docs")
	require.Error(t, err, "without the bot's directory the command cannot be judged, so the server does not start")
}

func TestMCPLocatorRefusesAServerIDThatIsNotSafeAsAFolderName(t *testing.T) {
	roots := func(context.Context, string) (string, error) { return realDirOf(t), nil }

	_, err := newMCPLocator(realDirOf(t), roots, fixedGrants{})(context.Background(), "b1", "../escape")
	require.Error(t, err)
}
