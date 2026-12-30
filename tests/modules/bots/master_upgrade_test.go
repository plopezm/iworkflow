package bots_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// masterHighestVersion is the newest migration of origin/master. A database upgraded by master stops here. goose refuses
// an unapplied version below the newest applied one, so every bots migration must be numbered above this one.
const masterHighestVersion int64 = 20261224120000

// botsVersions are the bots migrations in the order they run: create_bots, add_claude_code_provider, create_bot_schedules,
// create_bot_permissions_and_web, create_bot_guard_audit, bot_permissions_http_request, schedule_provenance, bot_tool_approval,
// bot_permission_detail, create_bot_workspace_access, bot_workspace_real_path, bot_workdir_real_path, create_bot_mcp_servers,
// bot_mcp_revision, create_bot_search_consent, add_codex_provider and create_bot_knowledge_jobs.
var botsVersions = []int64{
	20261224150000,
	20261224160000,
	20261224170000,
	20261224180000,
	20261224190000,
	20261224200000,
	20261224210000,
	20261225110000,
	20261225120000,
	20261225130000,
	20261225140000,
	20261225150000,
	20261225160000,
	20261225170000,
	20261226100000,
	20261227120000,
	20261228100000,
}

// botsTables are the tables the bots migrations create.
var botsTables = []string{
	"bot_providers", "bots", "bot_schedules", "bot_schedule_runs", "bot_notifications",
	"bot_permission_requests", "bot_permission_grants", "bot_fetch_exceptions", "bot_web_search", "bot_guard_audit",
	"bot_workspace_access", "bot_mcp_servers", "bot_search_consent", "bot_knowledge_jobs",
}

// masterTables are tables created by master's migrations. The bots migrations must leave them alone.
var masterTables = []string{"tasks", "task_btw_questions", "task_agent_sessions", "relay_nodes"}

// tablesPresent counts how many of the named tables exist.
func tablesPresent(t *testing.T, handle *sql.DB, names []string) int {
	t.Helper()
	return countRows(t, handle, fmt.Sprintf(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN (%s)`, quoteList(names)))
}

// appliedVersions counts how many of the given versions goose has recorded as applied.
func appliedVersions(t *testing.T, handle *sql.DB, versions []int64) int {
	t.Helper()
	list := make([]string, 0, len(versions))
	for _, version := range versions {
		list = append(list, fmt.Sprint(version))
	}
	return countRows(t, handle, fmt.Sprintf(
		`SELECT COUNT(DISTINCT version_id) FROM goose_db_version WHERE is_applied = 1 AND version_id IN (%s)`, strings.Join(list, ",")))
}

// quoteList renders names as a comma-separated list of SQL string literals. The names are constants of this file.
func quoteList(names []string) string {
	quoted := make([]string, 0, len(names))
	for _, name := range names {
		quoted = append(quoted, "'"+name+"'")
	}
	return strings.Join(quoted, ",")
}

// TestMasterUpgradedDatabaseReceivesEveryBotsMigration: a database at master's newest version takes every bots migration
// when the merged set starts, and the bots tables work afterwards with master's tables intact.
func TestMasterUpgradedDatabaseReceivesEveryBotsMigration(t *testing.T) {
	ctx := context.Background()
	for _, version := range botsVersions {
		assert.Greater(t, version, masterHighestVersion, "every bots migration follows master's newest one")
	}

	handle, provider := openPermissionDB(t, masterHighestVersion)
	require.Equal(t, 0, tablesPresent(t, handle, botsTables), "no bots table exists before the upgrade")
	require.Equal(t, len(masterTables), tablesPresent(t, handle, masterTables))

	_, err := provider.Up(ctx)
	require.NoError(t, err, "a database at master's version takes every bots migration")

	assert.Equal(t, len(botsVersions), appliedVersions(t, handle, botsVersions))
	assert.Equal(t, len(botsTables), tablesPresent(t, handle, botsTables))
	assert.Equal(t, len(masterTables), tablesPresent(t, handle, masterTables))
	assert.Equal(t, 2, countRows(t, handle, `SELECT COUNT(*) FROM pragma_table_info('bot_schedules') WHERE name IN ('prompt_by_bot', 'inherits_mark')`))
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name = 'result_pending_since'`))

	_, err = handle.ExecContext(ctx, `
		INSERT INTO bot_providers (id, name, kind, base_url, credential_kind, secret) VALUES ('p1', 'P', 'openai', 'https://api.example.com/v1', 'api_key', 'k');
		INSERT INTO bots (id, name, chat_provider_id, chat_model, workdir, toolsets) VALUES ('b1', 'Bot', 'p1', 'm', '/work', '[]');`)
	require.NoError(t, err, "the upgraded schema accepts a bot")
}

// TestBotsMigrationsRedoOnMasterUpgradedDatabase: the bots steps revert down to master's version, and applying them again
// (and redoing the newest one alone) restores the same schema, with master's tables untouched.
func TestBotsMigrationsRedoOnMasterUpgradedDatabase(t *testing.T) {
	ctx := context.Background()
	handle, provider := openPermissionDB(t, masterHighestVersion)

	_, err := provider.Up(ctx)
	require.NoError(t, err)

	_, err = provider.DownTo(ctx, masterHighestVersion)
	require.NoError(t, err, "every bots step reverts")
	assert.Equal(t, 0, tablesPresent(t, handle, botsTables), "Down removes every bots table")
	assert.Equal(t, 0, appliedVersions(t, handle, botsVersions))
	assert.Equal(t, len(masterTables), tablesPresent(t, handle, masterTables), "master's tables survive the reverts")
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM pragma_table_info('tasks') WHERE name = 'result_pending_since'`))

	_, err = provider.Up(ctx)
	require.NoError(t, err, "the bots steps apply again after Down")
	assert.Equal(t, len(botsTables), tablesPresent(t, handle, botsTables))
	assert.Equal(t, len(botsVersions), appliedVersions(t, handle, botsVersions))

	// The knowledge jobs step is the newest bots step: it reverts alone first, and the codex kind step is the one before it.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the knowledge jobs step reverts alone")
	assert.Equal(t, 0, tablesPresent(t, handle, []string{"bot_knowledge_jobs"}), "the knowledge jobs table goes")
	assert.Equal(t, 1, tablesPresent(t, handle, []string{"bot_providers"}), "the providers table stays")

	// The codex kind step reverts alone next, and the search consent table is the one before it.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the codex kind step reverts alone")
	assert.Equal(t, 1, tablesPresent(t, handle, []string{"bot_providers"}), "the providers table stays")
	assert.Equal(t, 1, tablesPresent(t, handle, []string{"bot_search_consent"}), "the search consent table is still applied")

	// The cloud account secrets step reverts alone next, and the accounts tables stay.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the cloud account secrets step reverts alone")
	assert.Equal(t, 0, tablesPresent(t, handle, []string{"cloud_account_secrets"}), "the secrets table goes")
	assert.Equal(t, 2, tablesPresent(t, handle, []string{"cloud_accounts", "cloud_account_bots"}), "the accounts tables stay")

	// The cloud accounts step reverts alone next.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the cloud accounts step reverts alone")
	assert.Equal(t, 0, tablesPresent(t, handle, []string{"cloud_accounts", "cloud_account_bots"}), "the cloud accounts tables go")

	// Then the search consent step reverts alone and leaves the MCP revision column before it.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the search consent step reverts alone")
	assert.Equal(t, 0, tablesPresent(t, handle, []string{"bot_search_consent"}), "the search consent table goes")
	assert.Equal(t, 1, columnCount(t, handle, "bot_mcp_servers", "revision"), "the MCP revision step before it is still applied")

	// Then the MCP revision column reverts alone and leaves the MCP servers table before it.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the MCP revision step reverts alone")
	assert.Equal(t, 0, columnCount(t, handle, "bot_mcp_servers", "revision"), "the MCP revision column goes")
	assert.Equal(t, 1, tablesPresent(t, handle, []string{"bot_mcp_servers"}), "the MCP servers table stays")

	// Then the MCP servers step reverts alone and leaves the bot directory record before it.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the MCP servers step reverts alone")
	assert.Equal(t, 0, tablesPresent(t, handle, []string{"bot_mcp_servers"}), "the MCP servers table goes")
	assert.Equal(t, 1, columnCount(t, handle, "bots", "workdir_real"), "the bot directory record step before it is still applied")

	// Then the bot directory record reverts and leaves the workspace access step before it.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the bot directory record step reverts alone")
	assert.Equal(t, 0, columnCount(t, handle, "bots", "workdir_real"), "the bot directory record column goes")
	assert.Equal(t, 1, columnCount(t, handle, "bot_workspace_access", "real_path"), "the workspace access real path is still applied")

	// Then the workspace access real path step reverts alone and leaves the table before it.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the real path step reverts alone")
	assert.Equal(t, 0, columnCount(t, handle, "bot_workspace_access", "real_path"), "the real path column goes")
	assert.Equal(t, 1, tablesPresent(t, handle, []string{"bot_workspace_access"}), "the workspace access table stays")

	// Then the workspace access step reverts alone and leaves the pending request detail step before it.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the workspace access step reverts alone")
	assert.Equal(t, 0, tablesPresent(t, handle, []string{"bot_workspace_access"}), "the workspace access table goes")
	assert.Equal(t, 1, columnCount(t, handle, "bot_permission_requests", "detail"), "the detail step before it is still applied")

	// Then the pending request detail step, the newest one left, reverts alone and leaves the tool approval step before it.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the pending request detail step reverts alone")
	assert.Equal(t, 0, columnCount(t, handle, "bot_permission_requests", "detail"), "the detail step reverted")
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM pragma_table_info('bot_permission_requests') WHERE name = 'summary'`), "the tool approval step before it is still applied")

	// The tool approval step reverts alone and leaves the schedule columns of the step before it.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "the tool approval step reverts alone")
	assert.Equal(t, 0, countRows(t, handle, `SELECT COUNT(*) FROM pragma_table_info('bot_permission_requests') WHERE name = 'summary'`))
	assert.Equal(t, 2, countRows(t, handle, `SELECT COUNT(*) FROM pragma_table_info('bot_schedules') WHERE name IN ('prompt_by_bot', 'inherits_mark')`), "the step before it is still applied")

	// Master's /btw conversations step runs between the schedule provenance step and the tool approval one.
	_, err = provider.Down(ctx)
	require.NoError(t, err, "master's /btw step reverts alone")

	_, err = provider.Down(ctx)
	require.NoError(t, err, "the schedule provenance step reverts alone")
	assert.Equal(t, 0, countRows(t, handle, `SELECT COUNT(*) FROM pragma_table_info('bot_schedules') WHERE name IN ('prompt_by_bot', 'inherits_mark')`))

	_, err = provider.Up(ctx)
	require.NoError(t, err, "redo of the reverted bots steps")
	assert.Equal(t, 2, countRows(t, handle, `SELECT COUNT(*) FROM pragma_table_info('bot_schedules') WHERE name IN ('prompt_by_bot', 'inherits_mark')`))
	assert.Equal(t, 1, countRows(t, handle, `SELECT COUNT(*) FROM pragma_table_info('bot_permission_requests') WHERE name = 'summary'`))
	assert.Equal(t, 1, columnCount(t, handle, "bot_permission_requests", "detail"))
	assert.Equal(t, len(botsVersions), appliedVersions(t, handle, botsVersions))
}
