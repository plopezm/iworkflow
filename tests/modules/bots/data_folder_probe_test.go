package bots_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// dataFolderSecret is the content of the file in the data folder that the probes try to reach.
const dataFolderSecret string = "TOKEN=DATA-FOLDER-SECRET"

// newDataFolderFixture returns the file and shell tools of a bot whose directory is root, with the app data folder dataDir
// denied to the guard, as the composition root denies it.
func newDataFolderFixture(t *testing.T, root string, dataDir string) toolFixture {
	t.Helper()
	bot := newToolBot(t, root, models.ToolFS, models.ToolBash)
	store, err := guard.NewMemoryStore(toolClock{}, &toolIDs{})
	require.NoError(t, err)
	audit := guard.NewMemoryAuditor()
	roots := tools.NewBotRoots(botRepo{bot: bot})
	g, err := guard.NewGuard(guard.Config{Roots: roots, Store: store, Auditor: audit, Clock: toolClock{}, Denied: []string{dataDir}})
	require.NoError(t, err)
	ex, err := guard.NewExecutor(guard.ExecConfig{Guard: g, Auditor: audit, Clock: toolClock{}, IDs: &toolIDs{}})
	require.NoError(t, err)
	provider, err := tools.NewBotTools(g, ex, roots)
	require.NoError(t, err)
	return toolFixture{
		t: t, root: root, bot: bot, g: g, store: store, audit: audit, exec: ex,
		registry: application.NewToolRegistry(provider),
	}
}

// dataFolderLayout creates base/bot (the bot's directory) and base/iwf (the data folder) with a token file in it.
func dataFolderLayout(t *testing.T) (base string, root string, dataDir string) {
	t.Helper()
	base = resolvedDir(t)
	root = filepath.Join(base, "bot")
	dataDir = filepath.Join(base, "iwf")
	require.NoError(t, os.Mkdir(root, 0o755))
	require.NoError(t, os.Mkdir(dataDir, 0o755))
	writeTestFile(t, filepath.Join(dataDir, "workspaces.db"), dataFolderSecret)
	return base, root, dataDir
}

// A file tool never reads, writes or edits the app data folder: not by a relative path, an absolute path, a link, nor from a
// directory that holds it. Nothing is asked, and no pending request is opened.
func TestFileToolsNeverReachTheDataFolder(t *testing.T) {
	_, root, dataDir := dataFolderLayout(t)
	require.NoError(t, os.Symlink(dataDir, filepath.Join(root, "db-link")))
	f := newDataFolderFixture(t, root, dataDir)
	secret := filepath.Join(dataDir, "workspaces.db")

	cases := []struct {
		name string
		tool string
		args map[string]any
	}{
		{"read by relative path", "read", map[string]any{"path": "../iwf/workspaces.db"}},
		{"read by absolute path", "read", map[string]any{"path": secret}},
		{"read through a link", "read", map[string]any{"path": "db-link/workspaces.db"}},
		{"write into the data folder", "write", map[string]any{"path": "../iwf/new.txt", "content": "x"}},
		{"edit inside the data folder", "edit", map[string]any{"path": secret, "old": "TOKEN", "new": "X", "replace_all": false}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := f.call(tc.tool, tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "the app's own data, which no bot reaches")
			assert.NotContains(t, err.Error(), "pending request", "refused, not asked")
			assert.NotContains(t, out, dataFolderSecret)
		})
	}
	got, err := os.ReadFile(secret)
	require.NoError(t, err)
	assert.Equal(t, dataFolderSecret, string(got), "the data folder is unchanged")
	assert.NoFileExists(t, filepath.Join(dataDir, "new.txt"))
}

// A directory that holds the data folder is still denied at use: a bot saved before the save rule, or a root that now holds it,
// never reaches the data folder through its own directory.
func TestFileToolsDenyTheDataFolderInsideTheBotDirectory(t *testing.T) {
	base, _, dataDir := dataFolderLayout(t)
	f := newDataFolderFixture(t, base, dataDir)

	_, err := f.call("read", map[string]any{"path": "iwf/workspaces.db"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the app's own data, which no bot reaches")
	assert.NotContains(t, err.Error(), "pending request", "refused, not asked")
	assert.NotContains(t, err.Error(), dataFolderSecret)
}
