package cloud_accounts_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/persistence"
)

// secretRows counts the stored secret rows of an account, read straight from SQLite.
func secretRows(t *testing.T, handle *sql.DB, accountID string) int {
	t.Helper()
	var count int
	require.NoError(t, handle.QueryRow(`SELECT COUNT(*) FROM cloud_account_secrets WHERE account_id = ?`, accountID).Scan(&count))
	return count
}

func TestSecretVaultKeepsOneValuePerAccountAndKindAndReplacesIt(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	store := persistence.NewAccountRepository(handle)
	vault := persistence.NewSecretVault(handle)
	require.NoError(t, store.Create(ctx, newGoogle(t, "acc-1", "gmail")))
	require.NoError(t, store.Create(ctx, newGoogle(t, "acc-2", "drive")))

	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretClientSecret, "first"))
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretClientSecret, "second"))
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretToken, `{"access_token":"t"}`))
	require.NoError(t, vault.Put(ctx, "acc-2", outbound.SecretClientSecret, "other"))

	got, err := vault.Get(ctx, "acc-1", outbound.SecretClientSecret)
	require.NoError(t, err)
	assert.Equal(t, "second", got, "a second Put replaces the value")
	assert.Equal(t, 2, secretRows(t, handle, "acc-1"), "one row per kind")
	got, err = vault.Get(ctx, "acc-2", outbound.SecretClientSecret)
	require.NoError(t, err)
	assert.Equal(t, "other", got, "the values of other accounts are not touched")
}

func TestSecretVaultReportsAMissingSecretAsNotFound(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	require.NoError(t, persistence.NewAccountRepository(handle).Create(ctx, newGoogle(t, "acc-1", "gmail")))
	vault := persistence.NewSecretVault(handle)

	_, err := vault.Get(ctx, "acc-1", outbound.SecretPassword)
	assert.ErrorIs(t, err, cerrors.ErrSecretNotFound)
	_, err = vault.Get(ctx, "unknown", outbound.SecretClientSecret)
	assert.ErrorIs(t, err, cerrors.ErrSecretNotFound)
}

func TestSecretVaultRefusesUnknownAccountsAndBadValuesAndKeepsStoredDataUnchanged(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	require.NoError(t, persistence.NewAccountRepository(handle).Create(ctx, newGoogle(t, "acc-1", "gmail")))
	vault := persistence.NewSecretVault(handle)
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretClientSecret, "kept"))

	err := vault.Put(ctx, "missing-account", outbound.SecretClientSecret, "orphan")
	assert.ErrorIs(t, err, cerrors.ErrAccountNotFound, "a secret needs its account row, so no orphan row exists")
	assert.Equal(t, 0, secretRows(t, handle, "missing-account"))

	err = vault.Put(ctx, "acc-1", outbound.SecretClientSecret, "")
	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount, "an empty secret is refused")
	err = vault.Put(ctx, "acc-1", outbound.SecretClientSecret, strings.Repeat("x", 64<<10+1))
	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount, "an oversized secret is refused")

	got, err := vault.Get(ctx, "acc-1", outbound.SecretClientSecret)
	require.NoError(t, err)
	assert.Equal(t, "kept", got, "refused writes leave the stored value as it was")
	assert.Equal(t, 1, secretRows(t, handle, "acc-1"))
}

func TestSecretVaultStoresTheValueAsItIsInTheDatabase(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	require.NoError(t, persistence.NewAccountRepository(handle).Create(ctx, newGoogle(t, "acc-1", "gmail")))
	require.NoError(t, persistence.NewSecretVault(handle).Put(ctx, "acc-1", outbound.SecretClientSecret, "plain-value"))

	var stored string
	require.NoError(t, handle.QueryRow(`SELECT value FROM cloud_account_secrets WHERE account_id = 'acc-1' AND kind = 'client_secret'`).Scan(&stored))
	assert.Equal(t, "plain-value", stored, "secrets live in SQLite as plain text, like the other integration tokens")
}

func TestDeletingAnAccountLeavesNoSecretRows(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	store := persistence.NewAccountRepository(handle)
	vault := persistence.NewSecretVault(handle)
	tokens := application.NewTokenBook(store, vault, nil, time.Now)
	created, err := application.NewCreateAccount(store, vault, func() (string, error) { return "acc-del", nil }).Execute(ctx, application.CreateAccountInput{
		Alias: "gmail_del", Kind: models.KindGoogle, Auth: models.AuthOAuth, Settings: models.Settings{ClientID: "c"}, ClientSecret: "app-secret",
	})
	require.NoError(t, err)
	require.NoError(t, vault.Put(ctx, created.ID(), outbound.SecretToken, `{"access_token":"x"}`))
	require.Equal(t, 2, secretRows(t, handle, created.ID()))

	require.NoError(t, application.NewDeleteAccount(store, vault, tokens).Execute(ctx, created.ID()))

	assert.Equal(t, 0, secretRows(t, handle, created.ID()), "no secret row outlives its account")
}

func TestAccountDeletedInTheStoreAlsoRemovesItsSecretRows(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	store := persistence.NewAccountRepository(handle)
	require.NoError(t, store.Create(ctx, newGoogle(t, "acc-1", "gmail")))
	require.NoError(t, persistence.NewSecretVault(handle).Put(ctx, "acc-1", outbound.SecretClientSecret, "s"))

	require.NoError(t, store.Delete(ctx, "acc-1"))

	assert.Equal(t, 0, secretRows(t, handle, "acc-1"), "the foreign key cascades the deletion to the secrets")
}

// TestAccountsConnectedBeforeTheSecretsTableNeedReconnection: accounts saved before the secrets table existed
// have no stored secret. The migration marks them disconnected, and their use fails with the not-connected error.
func TestAccountsConnectedBeforeTheSecretsTableNeedReconnection(t *testing.T) {
	ctx := context.Background()
	handle := dbtest.New(t)
	files, err := db.MigrationsFS()
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	require.NoError(t, err)
	_, err = provider.DownTo(ctx, 20261227100000)
	require.NoError(t, err)
	_, err = handle.Exec(`INSERT INTO cloud_accounts (id, alias, kind, auth, client_id, connected)
		VALUES ('old-1', 'old_gmail', 'google', 'oauth', 'client', 1)`)
	require.NoError(t, err)

	_, err = provider.Up(ctx)
	require.NoError(t, err)

	store := persistence.NewAccountRepository(handle)
	account, err := store.Get(ctx, "old-1")
	require.NoError(t, err)
	assert.False(t, account.Connected(), "the account shows as needing reconnection")

	vault := persistence.NewSecretVault(handle)
	tokens := application.NewTokenBook(store, vault, nil, time.Now)
	_, err = tokens.Load(ctx, "old-1")
	assert.ErrorIs(t, err, cerrors.ErrNotConnected, "use reports the missing credential instead of failing")
}
