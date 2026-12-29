package db_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/core/db/dbtest"
)

// codexPreviousVersion is the version of the migration before the codex kind (20261227110000, create_cloud_account_secrets).
const codexPreviousVersion int64 = 20261227110000

// downTo reverts the migrations above version through the migrator, which runs with foreign keys suspended as the upgrade does.
func downTo(t *testing.T, handle *sql.DB, version int64) error {
	t.Helper()
	migrator, err := db.NewMigrator(handle)
	require.NoError(t, err)
	_, err = migrator.DownTo(context.Background(), version)
	return err
}

// seedBotsWithChildren stores a bot with a schedule and a workspace grant, on the providers of the schema before the upgrade.
func seedBotsWithChildren(t *testing.T, handle *sql.DB) {
	t.Helper()
	statements := []string{
		`INSERT INTO bot_providers (id, name, kind, base_url, credential_kind, secret) VALUES ('p-openai', 'OpenAI', 'openai', 'https://api.example.test/v1', 'api_key', 'k1'), ('p-cc', 'Claude', 'claude-code', '', 'none', '')`,
		`INSERT INTO bots (id, name, chat_provider_id, chat_model, workdir, workdir_real) VALUES ('b1', 'Bot', 'p-cc', 'sonnet', '/srv/bot', '/srv/bot')`,
		`INSERT INTO bot_schedules (id, bot_id, name, prompt, kind, cron_expr, timezone, created_at, updated_at) VALUES ('s1', 'b1', 'Daily', 'summarise', 'recurring', '0 9 * * *', 'UTC', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
		`INSERT INTO bot_workspace_access (bot_id, workspace_id, write) VALUES ('b1', 'ws-1', 1)`,
	}
	for _, statement := range statements {
		_, err := handle.Exec(statement)
		require.NoError(t, err, statement)
	}
}

func countRows(t *testing.T, handle *sql.DB, table string) int {
	t.Helper()
	var count int
	require.NoError(t, handle.QueryRow("SELECT COUNT(*) FROM "+table).Scan(&count))
	return count
}

// brokenReferences counts the foreign keys that point at no row.
func brokenReferences(t *testing.T, handle *sql.DB) int {
	t.Helper()
	rows, err := handle.Query("PRAGMA foreign_key_check")
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	count := 0
	for rows.Next() {
		count++
	}
	require.NoError(t, rows.Err())
	return count
}

// execKeysOff runs a statement with foreign keys off, as rows of an earlier schema can be stored.
func execKeysOff(t *testing.T, handle *sql.DB, statement string) {
	t.Helper()
	ctx := context.Background()
	handle.SetMaxOpenConns(1)
	t.Cleanup(func() { handle.SetMaxOpenConns(0) })
	_, err := handle.ExecContext(ctx, "PRAGMA foreign_keys = OFF")
	require.NoError(t, err)
	_, err = handle.ExecContext(ctx, statement)
	require.NoError(t, err)
	_, err = handle.ExecContext(ctx, "PRAGMA foreign_keys = ON")
	require.NoError(t, err)
}

// faultyMigrations returns the embedded migrations with one change: the copy of the codex rebuild skips provider skip. No real
// migration does that; the test uses it to check that the rebuild's own guard catches a reference the rebuild loses.
func faultyMigrations(t *testing.T, skip string) fs.FS {
	t.Helper()
	files, err := db.MigrationsFS()
	require.NoError(t, err)
	entries, err := fs.ReadDir(files, ".")
	require.NoError(t, err)
	out := fstest.MapFS{}
	for _, entry := range entries {
		data, err := fs.ReadFile(files, entry.Name())
		require.NoError(t, err)
		out[entry.Name()] = &fstest.MapFile{Data: data}
	}
	const name = "20261227120000_add_codex_provider.sql"
	const copyStmt = "SELECT id, name, kind, base_url, credential_kind, secret FROM bot_providers;"
	data := out[name].Data
	require.Equal(t, 2, bytes.Count(data, []byte(copyStmt)), "the copy of the Up and of the Down")
	faulty := fmt.Sprintf("SELECT id, name, kind, base_url, credential_kind, secret FROM bot_providers WHERE id <> '%s';", skip)
	out[name].Data = bytes.Replace(data, []byte(copyStmt), []byte(faulty), 1)
	return out
}

// A database with a pre-existing orphan grant (a reference to a bot that is gone) migrates and starts, and the rows survive.
func TestAPreExistingOrphanMigratesAndStarts(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	require.NoError(t, downTo(t, handle, codexPreviousVersion))
	seedBotsWithChildren(t, handle)
	execKeysOff(t, handle, `INSERT INTO bot_workspace_access (bot_id, workspace_id, write) VALUES ('ghost', 'ws-1', 0)`)

	require.NoError(t, db.Migrate(ctx, handle), "the orphan does not stop the start")
	require.NoError(t, db.Migrate(ctx, handle), "the next start too")

	assert.Equal(t, 2, countRows(t, handle, "bot_providers"))
	assert.Equal(t, 1, countRows(t, handle, "bots"))
	assert.Equal(t, 1, countRows(t, handle, "bot_schedules"), "the schedules of a bot are not deleted by the upgrade")
	assert.Equal(t, 2, countRows(t, handle, "bot_workspace_access"), "the orphan and the bot's grant both survive")
	_, err := handle.ExecContext(ctx, `INSERT INTO bot_providers (id, name, kind, base_url, credential_kind, secret) VALUES ('p-codex', 'Codex', 'codex', '', 'none', '')`)
	require.NoError(t, err, "the codex kind is accepted")
}

// A rebuild that loses a referenced provider rolls back and stays pending, on the first run and on every restart.
func TestARebuildThatLosesAReferencedProviderRollsBackAndStaysPending(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	require.NoError(t, downTo(t, handle, codexPreviousVersion))
	seedBotsWithChildren(t, handle)
	faulty, err := db.NewMigratorFS(handle, faultyMigrations(t, "p-cc"))
	require.NoError(t, err)

	for range 2 {
		_, err = faulty.Up(ctx)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "CHECK constraint failed", "the guard of the rebuild fails the migration")
	}
	assert.Equal(t, 2, countRows(t, handle, "bot_providers"), "the rollback keeps every provider")
	var applied int
	require.NoError(t, handle.QueryRow(`SELECT COUNT(*) FROM goose_db_version WHERE version_id = 20261227120000 AND is_applied = 1`).Scan(&applied))
	assert.Equal(t, 0, applied, "the migration stays pending")
	_, err = handle.Exec(`INSERT INTO bot_providers (id, name, kind, base_url, credential_kind, secret) VALUES ('p-codex', 'Codex', 'codex', '', 'none', '')`)
	assert.Error(t, err, "the codex kind is not there after the rollback")
}

// The codex kind is stored after the upgrade, and the bots with their schedules and grants, and the providers they use, survive it.
func TestCodexProviderUpgradeKeepsBotsAndTheirRows(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	require.NoError(t, downTo(t, handle, codexPreviousVersion))
	seedBotsWithChildren(t, handle)

	require.NoError(t, db.Migrate(ctx, handle))

	assert.Equal(t, 2, countRows(t, handle, "bot_providers"))
	assert.Equal(t, 1, countRows(t, handle, "bots"))
	assert.Equal(t, 1, countRows(t, handle, "bot_schedules"), "the schedules of a bot are not deleted by the upgrade")
	assert.Equal(t, 1, countRows(t, handle, "bot_workspace_access"), "the workspace grants of a bot are not deleted by the upgrade")
	assert.Equal(t, 0, brokenReferences(t, handle), "every reference still resolves")
	var chatProvider, realPath string
	require.NoError(t, handle.QueryRow(`SELECT chat_provider_id, workdir_real FROM bots WHERE id = 'b1'`).Scan(&chatProvider, &realPath))
	assert.Equal(t, "p-cc", chatProvider)
	assert.Equal(t, "/srv/bot", realPath, "the columns added after the old schema survive")
	_, err := handle.ExecContext(ctx, `INSERT INTO bot_providers (id, name, kind, base_url, credential_kind, secret) VALUES ('p-codex', 'Codex', 'codex', '', 'none', '')`)
	require.NoError(t, err, "the codex kind is accepted")
}

// Reverting the upgrade is refused while a codex provider is stored, and the rows stay as they are.
func TestCodexProviderDownIsRefusedWhileACodexProviderIsStored(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	require.NoError(t, downTo(t, handle, codexPreviousVersion))
	seedBotsWithChildren(t, handle)
	require.NoError(t, db.Migrate(ctx, handle))
	_, err := handle.ExecContext(ctx, `INSERT INTO bot_providers (id, name, kind, base_url, credential_kind, secret) VALUES ('p-codex', 'Codex', 'codex', '', 'none', '')`)
	require.NoError(t, err)

	require.Error(t, downTo(t, handle, codexPreviousVersion), "the older constraint cannot hold a codex provider")
	assert.Equal(t, 3, countRows(t, handle, "bot_providers"))
	assert.Equal(t, 1, countRows(t, handle, "bots"))
	assert.Equal(t, 1, countRows(t, handle, "bot_schedules"))
}
