package cloud_accounts_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db"
	"iworkflow/internal/core/db/dbtest"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/persistence"
)

const ewsURL = "https://mail.example.com/EWS/Exchange.asmx"

// seedBots inserts a model provider and the bots that exist, as the bots module would.
func seedBots(t *testing.T, handle *sql.DB, ids ...string) {
	t.Helper()
	_, err := handle.Exec(`INSERT INTO bot_providers (id, name, kind, base_url) VALUES ('provider-1', 'P', 'openai', 'https://api.example.com')`)
	require.NoError(t, err)
	for _, id := range ids {
		_, err := handle.Exec(`INSERT INTO bots (id, name, chat_provider_id, chat_model, workdir) VALUES (?, ?, 'provider-1', 'm', '/work')`, id, id)
		require.NoError(t, err)
	}
}

func newGoogle(t *testing.T, id string, alias string) models.Account {
	t.Helper()
	account, err := models.NewAccount(id, alias, models.KindGoogle, models.AuthOAuth, models.Settings{ClientID: "client-" + id})
	require.NoError(t, err)
	return account
}

func newExchangePassword(t *testing.T, id string, alias string) models.Account {
	t.Helper()
	account, err := models.NewAccount(id, alias, models.KindExchange, models.AuthPassword, models.Settings{EWSURL: ewsURL, UserName: "CORP\\bot"})
	require.NoError(t, err)
	return account
}

func newADFS(t *testing.T, id string, alias string) models.Account {
	t.Helper()
	account, err := models.NewAccount(id, alias, models.KindExchange, models.AuthADFS, models.Settings{
		ClientID: "adfs-client", AuthorityURL: "https://adfs.example.com/adfs", ResourceURI: "https://mail.example.com/",
		RedirectPort: 8765, EWSURL: ewsURL,
	})
	require.NoError(t, err)
	return account
}

func TestCreateAndGetRoundTripEveryKindWithItsSettings(t *testing.T) {
	handle := dbtest.New(t)
	store := persistence.NewAccountRepository(handle)
	ctx := context.Background()
	ms, err := models.NewAccount("m1", "office", models.KindMicrosoft, models.AuthOAuth, models.Settings{ClientID: "ms-client", Tenant: "contoso.onmicrosoft.com"})
	require.NoError(t, err)

	for _, account := range []models.Account{newGoogle(t, "g1", "gmail"), ms, newADFS(t, "e1", "corp_adfs"), newExchangePassword(t, "e2", "corp_pw")} {
		require.NoError(t, store.Create(ctx, account))
	}

	got, err := store.Get(ctx, "m1")
	require.NoError(t, err)
	assert.Equal(t, models.KindMicrosoft, got.Kind())
	assert.Equal(t, "contoso.onmicrosoft.com", got.Settings().Tenant)
	assert.Equal(t, "ms-client", got.Settings().ClientID)
	assert.False(t, got.Connected())
	assert.Empty(t, got.BotIDs())

	adfs, err := store.Get(ctx, "e1")
	require.NoError(t, err)
	assert.Equal(t, models.AuthADFS, adfs.Auth())
	assert.Equal(t, 8765, adfs.Settings().RedirectPort)
	assert.Equal(t, "https://adfs.example.com/adfs", adfs.Settings().AuthorityURL)

	pw, err := store.Get(ctx, "e2")
	require.NoError(t, err)
	assert.Equal(t, "CORP\\bot", pw.Settings().UserName)
}

func TestGetAnUnknownAccountReportsNotFound(t *testing.T) {
	store := persistence.NewAccountRepository(dbtest.New(t))
	_, err := store.Get(context.Background(), "missing")
	assert.ErrorIs(t, err, cerrors.ErrAccountNotFound)
}

func TestAliasesAreUnique(t *testing.T) {
	store := persistence.NewAccountRepository(dbtest.New(t))
	ctx := context.Background()
	require.NoError(t, store.Create(ctx, newGoogle(t, "a", "work")))

	err := store.Create(ctx, newGoogle(t, "b", "work"))
	assert.ErrorIs(t, err, cerrors.ErrAliasTaken)
}

func TestListReturnsEveryAccountOrderedByAlias(t *testing.T) {
	store := persistence.NewAccountRepository(dbtest.New(t))
	ctx := context.Background()
	require.NoError(t, store.Create(ctx, newGoogle(t, "z", "zeta")))
	require.NoError(t, store.Create(ctx, newGoogle(t, "a", "alpha")))

	accounts, err := store.List(ctx)

	require.NoError(t, err)
	require.Len(t, accounts, 2)
	assert.Equal(t, "alpha", accounts[0].Alias())
	assert.Equal(t, "zeta", accounts[1].Alias())
}

func TestSetConnectionStoresOnlyTheStateAndAFixedMessage(t *testing.T) {
	handle := dbtest.New(t)
	store := persistence.NewAccountRepository(handle)
	ctx := context.Background()
	require.NoError(t, store.Create(ctx, newGoogle(t, "g", "gmail")))

	require.NoError(t, store.SetConnection(ctx, "g", true, ""))
	got, err := store.Get(ctx, "g")
	require.NoError(t, err)
	assert.True(t, got.Connected())

	require.NoError(t, store.SetConnection(ctx, "g", false, "the sign-in timed out, connect the account again"))
	got, err = store.Get(ctx, "g")
	require.NoError(t, err)
	assert.False(t, got.Connected())
	assert.Equal(t, "the sign-in timed out, connect the account again", got.LastError())

	assert.ErrorIs(t, store.SetConnection(ctx, "missing", true, ""), cerrors.ErrAccountNotFound)
}

func TestSetLastErrorKeepsTheConnectionStateAndRejectsAnUnknownAccount(t *testing.T) {
	handle := dbtest.New(t)
	store := persistence.NewAccountRepository(handle)
	ctx := context.Background()
	require.NoError(t, store.Create(ctx, newGoogle(t, "g", "gmail")))
	require.NoError(t, store.SetConnection(ctx, "g", true, ""))

	require.NoError(t, store.SetLastError(ctx, "g", "the sign-in failed, connect the account again"))

	got, err := store.Get(ctx, "g")
	require.NoError(t, err)
	assert.True(t, got.Connected(), "a failed sign-in does not change the connection state")
	assert.Equal(t, "the sign-in failed, connect the account again", got.LastError())
	assert.ErrorIs(t, store.SetLastError(ctx, "missing", "x"), cerrors.ErrAccountNotFound)
}

func TestSetBotsReplacesTheAssignmentAndListForBotFiltersIt(t *testing.T) {
	handle := dbtest.New(t)
	seedBots(t, handle, "bot-1", "bot-2")
	store := persistence.NewAccountRepository(handle)
	ctx := context.Background()
	require.NoError(t, store.Create(ctx, newGoogle(t, "g", "gmail")))
	require.NoError(t, store.Create(ctx, newGoogle(t, "h", "hub")))

	require.NoError(t, store.SetBots(ctx, "g", []string{"bot-1", "bot-2"}))
	require.NoError(t, store.SetBots(ctx, "g", []string{"bot-2"}))

	got, err := store.Get(ctx, "g")
	require.NoError(t, err)
	assert.Equal(t, []string{"bot-2"}, got.BotIDs())

	forBot1, err := store.ListForBot(ctx, "bot-1")
	require.NoError(t, err)
	assert.Empty(t, forBot1, "the bot that was removed sees nothing")

	forBot2, err := store.ListForBot(ctx, "bot-2")
	require.NoError(t, err)
	require.Len(t, forBot2, 1)
	assert.Equal(t, "gmail", forBot2[0].Alias())
}

func TestSetBotsRejectsAnUnknownBotAndKeepsThePreviousList(t *testing.T) {
	handle := dbtest.New(t)
	seedBots(t, handle, "bot-1")
	store := persistence.NewAccountRepository(handle)
	ctx := context.Background()
	require.NoError(t, store.Create(ctx, newGoogle(t, "g", "gmail")))
	require.NoError(t, store.SetBots(ctx, "g", []string{"bot-1"}))

	err := store.SetBots(ctx, "g", []string{"bot-1", "ghost"})

	assert.ErrorIs(t, err, cerrors.ErrBotNotFound)
	got, getErr := store.Get(ctx, "g")
	require.NoError(t, getErr)
	assert.Equal(t, []string{"bot-1"}, got.BotIDs(), "a failed assignment changes nothing")
}

func TestDeletingAnAccountRemovesItsAssignment(t *testing.T) {
	handle := dbtest.New(t)
	seedBots(t, handle, "bot-1")
	store := persistence.NewAccountRepository(handle)
	ctx := context.Background()
	require.NoError(t, store.Create(ctx, newGoogle(t, "g", "gmail")))
	require.NoError(t, store.SetBots(ctx, "g", []string{"bot-1"}))

	require.NoError(t, store.Delete(ctx, "g"))

	assert.ErrorIs(t, store.Delete(ctx, "g"), cerrors.ErrAccountNotFound)
	var rows int
	require.NoError(t, handle.QueryRow(`SELECT COUNT(*) FROM cloud_account_bots`).Scan(&rows))
	assert.Equal(t, 0, rows)
}

func TestDeletingABotRemovesItsAssignmentOnly(t *testing.T) {
	handle := dbtest.New(t)
	seedBots(t, handle, "bot-1", "bot-2")
	store := persistence.NewAccountRepository(handle)
	ctx := context.Background()
	require.NoError(t, store.Create(ctx, newGoogle(t, "g", "gmail")))
	require.NoError(t, store.SetBots(ctx, "g", []string{"bot-1", "bot-2"}))

	_, err := handle.Exec(`DELETE FROM bots WHERE id = 'bot-1'`)
	require.NoError(t, err)

	got, err := store.Get(ctx, "g")
	require.NoError(t, err)
	assert.Equal(t, []string{"bot-2"}, got.BotIDs())
	assert.Equal(t, "gmail", got.Alias(), "the account itself stays")
}

func TestTheSchemaHoldsNoSecretColumns(t *testing.T) {
	handle := dbtest.New(t)
	for _, table := range []string{"cloud_accounts", "cloud_account_bots"} {
		rows, err := handle.Query(`SELECT name FROM pragma_table_info(?)`, table)
		require.NoError(t, err)
		for rows.Next() {
			var column string
			require.NoError(t, rows.Scan(&column))
			for _, forbidden := range []string{"secret", "token", "password", "key"} {
				assert.False(t, strings.Contains(column, forbidden), "%s.%s must not hold secrets", table, column)
			}
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
	}
}

func TestTheDatabaseRejectsAuthThatDoesNotMatchTheKind(t *testing.T) {
	handle := dbtest.New(t)
	_, err := handle.Exec(`INSERT INTO cloud_accounts (id, alias, kind, auth) VALUES ('x', 'bad', 'google', 'adfs')`)
	assert.Error(t, err)
	_, err = handle.Exec(`INSERT INTO cloud_accounts (id, alias, kind, auth) VALUES ('y', 'bad2', 'exchange', 'oauth')`)
	assert.Error(t, err)
}

func TestMigrationGoesDownAndUpAgain(t *testing.T) {
	handle := dbtest.New(t)
	ctx := context.Background()
	files, err := db.MigrationsFS()
	require.NoError(t, err)
	provider, err := goose.NewProvider(goose.DialectSQLite3, handle, files)
	require.NoError(t, err)

	_, err = provider.DownTo(ctx, 20261225170000)
	require.NoError(t, err)
	assert.False(t, tableExists(t, handle, "cloud_accounts"), "down removes the accounts table")
	assert.False(t, tableExists(t, handle, "cloud_account_bots"), "down removes the assignment table")

	_, err = provider.Up(ctx)
	require.NoError(t, err)
	assert.True(t, tableExists(t, handle, "cloud_accounts"))
	assert.True(t, tableExists(t, handle, "cloud_account_bots"))
}

func tableExists(t *testing.T, handle *sql.DB, name string) bool {
	t.Helper()
	var count int
	require.NoError(t, handle.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&count))
	return count == 1
}

// Compile-time check that the repository is the store port.
var _ outbound.AccountStore = (*persistence.AccountRepository)(nil)
