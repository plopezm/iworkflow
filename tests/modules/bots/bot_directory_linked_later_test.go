package bots_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A bot whose directory is replaced, after the save, by a link into the app data folder is refused at its next use: the file tools
// read nothing from the data folder, and the refusal says why. The check runs at use, not only when the bot is saved.
func TestBotDirectoryLinkedIntoTheDataFolderAfterSaveIsRefusedAtUse(t *testing.T) {
	base := resolvedDir(t)
	root := filepath.Join(base, "bot")
	dataDir := filepath.Join(base, "iwf")
	require.NoError(t, os.Mkdir(root, 0o755))
	require.NoError(t, os.Mkdir(dataDir, 0o755))
	writeTestFile(t, filepath.Join(dataDir, "workspaces.db"), dataFolderSecret)
	f := newDataFolderFixture(t, root, dataDir)
	require.NoError(t, os.Rename(root, filepath.Join(base, "bot-moved-aside")))
	require.NoError(t, os.Symlink(dataDir, root), "the directory is now a link into the data folder")

	out, err := f.call("read", map[string]any{"path": "workspaces.db"})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "inside the app data folder")
	assert.NotContains(t, out, dataFolderSecret)
}
