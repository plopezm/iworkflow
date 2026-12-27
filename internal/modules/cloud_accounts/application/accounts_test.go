package application_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

func sequenceIDs() application.NewID {
	n := 0
	return func() (string, error) {
		n++
		return fmt.Sprintf("acc-%d", n), nil
	}
}

func googleInput(alias string) application.CreateAccountInput {
	return application.CreateAccountInput{
		Alias:    alias,
		Kind:     models.KindGoogle,
		Auth:     models.AuthOAuth,
		Settings: models.Settings{ClientID: "client-id"},
	}
}

func exchangePasswordInput(alias string) application.CreateAccountInput {
	return application.CreateAccountInput{
		Alias: alias, Kind: models.KindExchange, Auth: models.AuthPassword,
		Settings: models.Settings{EWSURL: "https://mail.example.com/EWS/Exchange.asmx", UserName: "CORP\\bot"},
	}
}

func TestCreateAccountStoresTheConfigurationAndNoBotsByDefault(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(context.Background(), googleInput("work_mail"))

	require.NoError(t, err)
	assert.Equal(t, "acc-1", created.ID())
	assert.Equal(t, "client-id", created.Settings().ClientID)
	assert.Empty(t, created.BotIDs())
	assert.False(t, created.Connected())
	assert.Empty(t, vault.Kinds("acc-1"), "no secret was given, so the vault stays empty")
}

func TestCreateAccountPutsTheClientSecretOnlyInTheVault(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	input := googleInput("work_mail")
	input.ClientSecret = "super-secret-value"

	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(context.Background(), input)

	require.NoError(t, err)
	assert.Equal(t, []outbound.SecretKind{outbound.SecretClientSecret}, vault.Kinds(created.ID()))
	assert.NotContains(t, fmt.Sprintf("%+v", created), "super-secret-value")
}

func TestCreateAccountRemovesTheSecretWhenTheAliasIsTaken(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	ids := sequenceIDs()
	_, err := application.NewCreateAccount(store, vault, ids).Execute(ctx, googleInput("work_mail"))
	require.NoError(t, err)

	duplicate := googleInput("work_mail")
	duplicate.ClientSecret = "another-secret"
	_, err = application.NewCreateAccount(store, vault, ids).Execute(ctx, duplicate)

	assert.ErrorIs(t, err, cerrors.ErrAliasTaken)
	assert.Empty(t, vault.Kinds("acc-2"), "the secret of the rejected account is removed")
	assert.Len(t, mustList(t, store), 1)
}

func TestCreateAccountRejectsInvalidInputBeforeAnyWrite(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()

	bad := googleInput("Bad Alias")
	bad.ClientSecret = "secret"
	_, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, bad)
	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount)
	assert.Equal(t, 0, vault.puts, "an invalid account writes nothing to the vault")
	assert.Empty(t, mustList(t, store))

	passwordWithSecret := exchangePasswordInput("mail")
	passwordWithSecret.ClientSecret = "secret"
	_, err = application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, passwordWithSecret)
	assert.ErrorIs(t, err, cerrors.ErrWrongAuth, "a password account has no client secret")
	assert.Equal(t, 0, vault.puts)
}

func TestCreateAccountFailsClearlyWhenTheSecretStoreIsUnavailable(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	vault.putErr = cerrors.ErrSecretStoreUnavailable
	input := googleInput("work_mail")
	input.ClientSecret = "secret"

	_, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(context.Background(), input)

	assert.ErrorIs(t, err, cerrors.ErrSecretStoreUnavailable)
	assert.Empty(t, mustList(t, store), "no account is stored without its secret")
}

func TestListAccountsReturnsEveryAccountByAlias(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	create := application.NewCreateAccount(store, vault, sequenceIDs())
	_, err := create.Execute(ctx, googleInput("zeta"))
	require.NoError(t, err)
	_, err = create.Execute(ctx, googleInput("alpha"))
	require.NoError(t, err)

	accounts, err := application.NewListAccounts(store).Execute(ctx)

	require.NoError(t, err)
	require.Len(t, accounts, 2)
	assert.Equal(t, "alpha", accounts[0].Alias())
	assert.Equal(t, "zeta", accounts[1].Alias())
}

func TestDeleteAccountRemovesEverySecretAndTheAssignment(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	input := googleInput("work_mail")
	input.ClientSecret = "secret"
	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, input)
	require.NoError(t, err)
	require.NoError(t, vault.Put(ctx, created.ID(), outbound.SecretToken, `{"access_token":"x"}`))
	_, err = application.NewAssignBots(store).Execute(ctx, created.ID(), []string{"bot-1"})
	require.NoError(t, err)

	tokens := application.NewTokenBook(store, vault, &fakeOAuth{}, nil)
	require.NoError(t, application.NewDeleteAccount(store, vault, tokens).Execute(ctx, created.ID()))

	assert.Empty(t, vault.Kinds(created.ID()))
	assert.Empty(t, mustList(t, store))
	_, err = store.Get(ctx, created.ID())
	assert.ErrorIs(t, err, cerrors.ErrAccountNotFound)
}

func TestDeleteAccountKeepsTheAccountWhenTheVaultFails(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, googleInput("work_mail"))
	require.NoError(t, err)
	vault.deleteErr = cerrors.ErrSecretStoreUnavailable

	tokens := application.NewTokenBook(store, vault, &fakeOAuth{}, nil)
	err = application.NewDeleteAccount(store, vault, tokens).Execute(ctx, created.ID())

	assert.ErrorIs(t, err, cerrors.ErrSecretStoreUnavailable)
	assert.Equal(t, created.ID(), mustGet(t, store, created.ID()).ID(), "the account stays so the user can retry")
}

func TestDeleteUnknownAccountReportsNotFound(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	tokens := application.NewTokenBook(store, vault, &fakeOAuth{}, nil)
	err := application.NewDeleteAccount(store, vault, tokens).Execute(context.Background(), "nope")
	assert.ErrorIs(t, err, cerrors.ErrAccountNotFound)
}

func TestAssignBotsReplacesTheListAndAnEmptyListHidesTheAccount(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, googleInput("work_mail"))
	require.NoError(t, err)
	assign := application.NewAssignBots(store)
	list := application.NewListBotAccounts(store)

	updated, err := assign.Execute(ctx, created.ID(), []string{"bot-2", "bot-1", "bot-2"})
	require.NoError(t, err)
	assert.Equal(t, []string{"bot-1", "bot-2"}, updated.BotIDs())

	visible, err := list.Execute(ctx, "bot-1")
	require.NoError(t, err)
	require.Len(t, visible, 1)

	none, err := list.Execute(ctx, "bot-3")
	require.NoError(t, err)
	assert.Empty(t, none, "a bot not assigned sees no account")

	_, err = assign.Execute(ctx, created.ID(), nil)
	require.NoError(t, err)
	visible, err = list.Execute(ctx, "bot-1")
	require.NoError(t, err)
	assert.Empty(t, visible)
}

func TestAssignBotsRejectsBlankIDsAndUnknownAccounts(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, googleInput("work_mail"))
	require.NoError(t, err)
	assign := application.NewAssignBots(store)

	_, err = assign.Execute(ctx, created.ID(), []string{"bot-1", "  "})
	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount)
	assert.Empty(t, mustGet(t, store, created.ID()).BotIDs())

	_, err = assign.Execute(ctx, "missing", []string{"bot-1"})
	assert.ErrorIs(t, err, cerrors.ErrAccountNotFound)
}

func TestAssignBotsReportsAnUnknownBot(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	store.anyBot = false
	store.knownBot = map[string]bool{"bot-1": true}
	ctx := context.Background()
	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, googleInput("work_mail"))
	require.NoError(t, err)

	_, err = application.NewAssignBots(store).Execute(ctx, created.ID(), []string{"ghost"})
	assert.ErrorIs(t, err, cerrors.ErrBotNotFound)
}

func TestListBotAccountsNeedsABotID(t *testing.T) {
	_, err := application.NewListBotAccounts(newFakeStore()).Execute(context.Background(), " ")
	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount)
}

func TestSetExchangePasswordStoresOnlyInTheVaultAndMarksConnected(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, exchangePasswordInput("ex"))
	require.NoError(t, err)

	require.NoError(t, application.NewSetExchangePassword(store, vault, passwordBook(store, vault)).Execute(ctx, created.ID(), "p@ss word"))

	assert.Equal(t, []outbound.SecretKind{outbound.SecretPassword}, vault.Kinds(created.ID()))
	stored := mustGet(t, store, created.ID())
	assert.True(t, stored.Connected())
	assert.NotContains(t, fmt.Sprintf("%+v", stored), "p@ss word")
}

func TestSetExchangePasswordRefusesOtherAccountsAndEmptyPasswords(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	ids := sequenceIDs()
	oauthAccount, err := application.NewCreateAccount(store, vault, ids).Execute(ctx, googleInput("g"))
	require.NoError(t, err)
	password, err := application.NewCreateAccount(store, vault, ids).Execute(ctx, exchangePasswordInput("ex"))
	require.NoError(t, err)
	set := application.NewSetExchangePassword(store, vault, passwordBook(store, vault))

	assert.ErrorIs(t, set.Execute(ctx, oauthAccount.ID(), "pw"), cerrors.ErrWrongAuth)
	assert.ErrorIs(t, set.Execute(ctx, password.ID(), "   "), cerrors.ErrInvalidAccount)
	assert.ErrorIs(t, set.Execute(ctx, "missing", "pw"), cerrors.ErrAccountNotFound)
	assert.Equal(t, 0, vault.puts)
}

func TestSetClientSecretReplacesTheSecretAndRefusesOtherAccounts(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	ids := sequenceIDs()
	oauth, err := application.NewCreateAccount(store, vault, ids).Execute(ctx, googleInput("g"))
	require.NoError(t, err)
	password, err := application.NewCreateAccount(store, vault, ids).Execute(ctx, exchangePasswordInput("ex"))
	require.NoError(t, err)
	adfs, err := application.NewCreateAccount(store, vault, ids).Execute(ctx, adfsInput("adfs"))
	require.NoError(t, err)
	set := application.NewSetClientSecret(store, vault, passwordBook(store, vault))

	require.NoError(t, set.Execute(ctx, oauth.ID(), "first"))
	require.NoError(t, set.Execute(ctx, oauth.ID(), "second"))
	assert.Equal(t, "second", vault.items[vaultKey(oauth.ID(), outbound.SecretClientSecret)], "a second write replaces the first")
	assert.ErrorIs(t, set.Execute(ctx, password.ID(), "s"), cerrors.ErrWrongAuth)
	assert.ErrorIs(t, set.Execute(ctx, adfs.ID(), "s"), cerrors.ErrWrongAuth)
	assert.ErrorIs(t, set.Execute(ctx, oauth.ID(), "  "), cerrors.ErrInvalidAccount)
	assert.Equal(t, 2, vault.puts, "refused secrets are never stored")
}

func TestPasswordCredentialsReturnTheStoredPairAndHideThePassword(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, exchangePasswordInput("ex"))
	require.NoError(t, err)
	credentials := application.NewPasswordCredentials(store, vault)

	_, err = credentials.Execute(ctx, created.ID())
	assert.ErrorIs(t, err, cerrors.ErrNotConnected, "no password stored yet")

	require.NoError(t, application.NewSetExchangePassword(store, vault, passwordBook(store, vault)).Execute(ctx, created.ID(), "s3cret-pass"))
	got, err := credentials.Execute(ctx, created.ID())

	require.NoError(t, err)
	assert.Equal(t, "CORP\\bot", got.UserName)
	assert.Equal(t, "s3cret-pass", got.Password)
	assert.NotContains(t, fmt.Sprintf("%v %+v %#v", got, got, got), "s3cret-pass")
}

func TestPasswordCredentialsRefuseOAuthAccounts(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(context.Background(), googleInput("g"))
	require.NoError(t, err)

	_, err = application.NewPasswordCredentials(store, vault).Execute(context.Background(), created.ID())
	assert.True(t, errors.Is(err, cerrors.ErrWrongAuth))
}

func mustList(t *testing.T, store *fakeStore) []models.Account {
	t.Helper()
	accounts, err := store.List(context.Background())
	require.NoError(t, err)
	return accounts
}

func mustGet(t *testing.T, store *fakeStore, id string) models.Account {
	t.Helper()
	account, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	return account
}
