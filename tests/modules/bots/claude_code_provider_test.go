package bots_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// insertRaw writes a provider row past the domain, to test what the schema itself accepts.
func insertRaw(t *testing.T, handle *sql.DB, id string, kind string, credential string, secret string) error {
	t.Helper()
	_, err := handle.Exec(`INSERT INTO bot_providers (id, name, kind, base_url, credential_kind, secret) VALUES (?, ?, ?, '', ?, ?)`,
		id, "Raw "+id, kind, credential, secret)
	return err
}

func TestClaudeCodeProviderRoundTripsWithoutSecret(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	repo := persistence.NewRepository(handle)
	provider, err := models.NewProvider("cc", "Claude Code", models.KindClaudeCode, "", "", "")
	require.NoError(t, err)
	require.NoError(t, repo.SaveProvider(ctx, provider))

	got, err := repo.GetProvider(ctx, "cc")
	require.NoError(t, err)
	assert.Equal(t, models.KindClaudeCode, got.Kind())
	assert.Equal(t, models.CredentialNone, got.Credential())
	assert.False(t, got.HasSecret())
	assert.Empty(t, got.BaseURL())

	list, err := repo.ListProviders(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
}

func TestSchemaAcceptsClaudeCodeAndRejectsUnknownKinds(t *testing.T) {
	handle := dbtest.New(t)

	require.NoError(t, insertRaw(t, handle, "ok-cc", "claude-code", "none", ""))
	require.NoError(t, insertRaw(t, handle, "ok-oa", "openai", "api_key", ""))
	assert.Error(t, insertRaw(t, handle, "bad-kind", "gemini", "api_key", ""), "the kind CHECK still refuses unknown kinds")
	assert.Error(t, insertRaw(t, handle, "bad-cred", "openai", "cookie", ""), "the credential CHECK still refuses unknown kinds")
}

// TestStoredAnthropicTokenStaysReadableAndIsRetired: a row written before this change is still listed; a chat call
// through it is refused by the chat adapter (see the api tests), and the listing never fails.
func TestStoredAnthropicTokenStaysReadableAndIsRetired(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	require.NoError(t, insertRaw(t, handle, "legacy", "anthropic", "token", "sub-secret-123"))
	repo := persistence.NewRepository(handle)

	list, err := repo.ListProviders(ctx)
	require.NoError(t, err, "one legacy row must not make the list unreadable")
	require.Len(t, list, 1)
	assert.True(t, list[0].Retired())
	assert.NotContains(t, list[0].String(), "sub-secret-123")

	_, err = repo.GetProvider(ctx, "legacy")
	require.NoError(t, err)
}

// TestMigrationDownRefusesWhileClaudeCodeRowsExistAndRedoKeepsBots: the goose down/up cycle of the rebuild. Down must
// refuse, roll back and keep every bot; once the claude-code provider is gone, Down and Up keep the bots and providers.
func TestMigrationDownRefusesWhileClaudeCodeRowsExistAndRedoKeepsBots(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	require.NoError(t, insertRaw(t, handle, "oa", "openai", "api_key", ""))
	require.NoError(t, insertRaw(t, handle, "cc", "claude-code", "none", ""))
	_, err := handle.Exec(`INSERT INTO bots (id, name, chat_provider_id, chat_model, workdir) VALUES ('b1', 'Bot', 'oa', 'm', '/work')`)
	require.NoError(t, err)

	files, err := db.MigrationsFS()
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	require.NoError(t, err)
	// Migrations newer than claude-code (the bot schedules) are stepped back first, so the step under test is claude-code's.
	_, err = provider.DownTo(ctx, 20261224160000)
	require.NoError(t, err)

	_, err = provider.Down(ctx)
	require.Error(t, err, "down must refuse while a claude-code provider is stored")
	assertCounts(t, handle, 2, 1)

	_, err = handle.Exec(`DELETE FROM bot_providers WHERE id = 'cc'`)
	require.NoError(t, err)
	_, err = provider.Down(ctx)
	require.NoError(t, err)
	_, err = provider.Up(ctx)
	require.NoError(t, err)
	assertCounts(t, handle, 1, 1)
	require.NoError(t, insertRaw(t, handle, "cc2", "claude-code", "none", ""), "the redone schema accepts claude-code again")
}

func assertCounts(t *testing.T, handle *sql.DB, providers int, bots int) {
	t.Helper()
	var gotProviders, gotBots int
	require.NoError(t, handle.QueryRow(`SELECT COUNT(*) FROM bot_providers`).Scan(&gotProviders))
	require.NoError(t, handle.QueryRow(`SELECT COUNT(*) FROM bots`).Scan(&gotBots))
	assert.Equal(t, providers, gotProviders, "providers")
	assert.Equal(t, bots, gotBots, "bots")
}
