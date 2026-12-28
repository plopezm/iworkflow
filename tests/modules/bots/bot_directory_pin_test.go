package bots_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// beforeBotDirectoryRecord is the last migration before the bot's directory record.
const beforeBotDirectoryRecord int64 = 20261225140000

// pinSetup opens a migrated database, saves the chat provider every bot of these tests uses and returns the repository with
// the database handle.
func pinSetup(t *testing.T) (*persistence.Repository, *sql.DB, context.Context) {
	t.Helper()
	ctx := context.Background()
	handle := dbtest.New(t)
	repo := persistence.NewRepository(handle)
	provider, err := models.NewProvider("cc", "Claude Code", models.KindClaudeCode, "", "", "")
	require.NoError(t, err)
	require.NoError(t, repo.SaveProvider(ctx, provider))
	return repo, handle, ctx
}

// pinBot builds bot b1 in dir, as the composition root saves it.
func pinBot(t *testing.T, dir string) models.Bot {
	t.Helper()
	bot, err := models.NewBot("b1", models.BotSpec{
		Name: "Bot", Chat: models.ModelRef{ProviderID: "cc", Model: "m"}, Workdir: dir, Toolsets: []models.Toolset{models.ToolFS, models.ToolBash},
	})
	require.NoError(t, err)
	return bot
}

// TestSaveRecordsTheRealPathOfTheDirectory: a saved bot carries the real path its directory had at the save; a directory that
// was a link keeps its configured path and records the folder it leads to.
func TestSaveRecordsTheRealPathOfTheDirectory(t *testing.T) {
	repo, _, ctx := pinSetup(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	target := filepath.Join(base, "real")
	link := filepath.Join(base, "link")
	require.NoError(t, os.Mkdir(target, 0o755))
	require.NoError(t, os.Symlink(target, link))

	require.NoError(t, repo.SaveBot(ctx, pinBot(t, link)))

	got, err := repo.GetBot(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, link, got.Workdir())
	assert.Equal(t, target, got.RealWorkdir())
}

// TestUpdateRecordsTheDirectoryItIsSavedWith: saving a bot with another directory records that directory.
func TestUpdateRecordsTheDirectoryItIsSavedWith(t *testing.T) {
	repo, _, ctx := pinSetup(t)
	first := filepath.Join(realDirOf(t), "first")
	second := filepath.Join(realDirOf(t), "second")
	require.NoError(t, os.Mkdir(first, 0o755))
	require.NoError(t, os.Mkdir(second, 0o755))
	require.NoError(t, repo.SaveBot(ctx, pinBot(t, first)))

	require.NoError(t, repo.UpdateBot(ctx, pinBot(t, second)))

	got, err := repo.GetBot(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, second, got.RealWorkdir())
}

// TestLegacyBotRecordsItsDirectoryOnFirstUse: a bot saved before the record existed has none; the first use of its directory
// records it, and the directory is then granted.
func TestLegacyBotRecordsItsDirectoryOnFirstUse(t *testing.T) {
	repo, handle, ctx := pinSetup(t)
	dir := realDirOf(t)
	require.NoError(t, repo.SaveBot(ctx, pinBot(t, dir)))
	_, err := handle.ExecContext(ctx, `UPDATE bots SET workdir_real = '' WHERE id = 'b1'`)
	require.NoError(t, err)

	root, err := tools.NewBotRoots(repo, unusedDataFolder)(ctx, "b1")

	require.NoError(t, err)
	assert.Equal(t, dir, root)
	got, err := repo.GetBot(ctx, "b1")
	require.NoError(t, err)
	assert.Equal(t, dir, got.RealWorkdir())
}

// TestMovedBotDirectoryLinkedToReadOnlyWorkspaceCannotBeWritten is the regression for the link swap: the bot's directory is
// moved aside and its path linked to a workspace assigned to the bot read-only. A write through the file tools must not
// succeed, and no file may appear in the workspace.
func TestMovedBotDirectoryLinkedToReadOnlyWorkspaceCannotBeWritten(t *testing.T) {
	repo, _, ctx := pinSetup(t)
	base := realDirOf(t)
	dir := filepath.Join(base, "bot")
	workspace := filepath.Join(base, "workspace")
	require.NoError(t, os.Mkdir(dir, 0o755))
	require.NoError(t, os.Mkdir(workspace, 0o755))
	bot := pinBot(t, dir)
	require.NoError(t, repo.SaveBot(ctx, bot))
	saved, err := repo.GetBot(ctx, "b1")
	require.NoError(t, err)

	roots := tools.NewBotRoots(repo, unusedDataFolder)
	store, err := guard.NewMemoryStore(toolClock{}, &toolIDs{})
	require.NoError(t, err)
	audit := guard.NewMemoryAuditor()
	grants := pinGrants{{WorkspaceID: "ws-1", Name: "Read only", Path: workspace, Write: false}}
	g, err := guard.NewGuard(guard.Config{
		Roots: roots, Store: store, Auditor: audit, Clock: toolClock{}, Extra: tools.NewBotExtraRoots(grants),
	})
	require.NoError(t, err)
	executor, err := guard.NewExecutor(guard.ExecConfig{Guard: g, Auditor: audit, Clock: toolClock{}, IDs: &toolIDs{}})
	require.NoError(t, err)
	provider, err := tools.NewBotTools(g, executor, roots)
	require.NoError(t, err)
	var write outbound.Tool
	for _, tool := range provider(saved) {
		if tool.Name() == "write" {
			write = tool
		}
	}
	require.NotNil(t, write)

	require.NoError(t, os.Rename(dir, dir+".moved"))
	require.NoError(t, os.Symlink(workspace, dir))
	args, err := json.Marshal(map[string]string{"path": "pwned.txt", "content": "owned"})
	require.NoError(t, err)
	_, err = write.Execute(ctx, args)

	require.Error(t, err, "a write through a replaced directory must not succeed")
	assert.Contains(t, err.Error(), "save the bot again")
	assert.NoFileExists(t, filepath.Join(workspace, "pwned.txt"))
	for _, event := range audit.Events() {
		assert.NotEqual(t, guard.OutcomeRequested, event.Outcome, "the write must not open a request for the user")
	}
}

// TestBotDirectoryRecordUpgradeKeepsBotsAndRecordsNothing: the upgrade keeps every bot and its directory, and the existing bots
// have no record until their first use; the downgrade removes the column and keeps the bots.
func TestBotDirectoryRecordUpgradeKeepsBotsAndRecordsNothing(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, beforeBotDirectoryRecord)
	_, err := handle.ExecContext(ctx, `
		INSERT INTO bot_providers (id, name, kind, base_url) VALUES ('p', 'P', 'openai', 'https://x');
		INSERT INTO bots (id, name, chat_provider_id, chat_model, workdir) VALUES ('b1', 'Bot', 'p', 'm', '/work/bot');`)
	require.NoError(t, err)

	_, err = provider.Up(ctx)
	require.NoError(t, err)

	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bots WHERE id = 'b1' AND workdir = '/work/bot' AND workdir_real = ''`))
	_, err = handle.ExecContext(ctx, `UPDATE bots SET workdir_real = 'relative' WHERE id = 'b1'`)
	assert.Error(t, err, "the record must be an absolute path")

	// The codex kind, search consent, MCP revision and MCP servers steps are newer than the record: they revert first, and the
	// record reverts after them.
	_, err = provider.Down(ctx)
	require.NoError(t, err)
	_, err = provider.Down(ctx)
	require.NoError(t, err)
	_, err = provider.Down(ctx)
	require.NoError(t, err)
	_, err = provider.Down(ctx)
	require.NoError(t, err)
	_, err = provider.Down(ctx)
	require.NoError(t, err)

	assert.Equal(t, 0, columnCount(t, handle, "bots", "workdir_real"))
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM bots WHERE id = 'b1' AND workdir = '/work/bot'`))
}

// pinGrants gives bot b1 the workspaces it is listed with.
type pinGrants []models.GrantedWorkspace

// Granted returns the workspaces, whatever the bot.
func (g pinGrants) Granted(context.Context, string) ([]models.GrantedWorkspace, error) {
	return g, nil
}

// realDirOf returns a fresh directory whose path is already resolved.
func realDirOf(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}
