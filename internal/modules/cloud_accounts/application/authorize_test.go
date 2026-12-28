package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

// adfsInput is an AD FS account whose EWS host is mail.example.com.
func adfsInput(alias string) application.CreateAccountInput {
	return application.CreateAccountInput{
		Alias: alias, Kind: models.KindExchange, Auth: models.AuthADFS,
		Settings: models.Settings{
			ClientID: "adfs-client", AuthorityURL: "https://adfs.example.com/adfs", ResourceURI: "https://mail.example.com/",
			RedirectPort: 8765, EWSURL: "https://mail.example.com/EWS/Exchange.asmx",
		},
	}
}

func TestAuthorizationOfAnOAuthAccountAllowsOnlyItsProviderHosts(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	account, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, googleInput("g"))
	require.NoError(t, err)
	tokens := application.NewTokenBook(store, vault, &fakeOAuth{}, clockAt(fixedNow))

	grant, err := application.NewAuthorizeAccount(store, tokens).Execute(ctx, account.ID())

	require.NoError(t, err)
	assert.Equal(t, account.ID(), grant.Account().ID())
	assert.True(t, grant.AllowsHost("gmail.googleapis.com"))
	assert.True(t, grant.AllowsHost("WWW.GOOGLEAPIS.COM"), "host names are case-insensitive")
	assert.False(t, grant.AllowsHost("graph.microsoft.com"))
	assert.False(t, grant.AllowsHost("googleapis.com.evil.example.test"))
}

func TestAuthorizationOfAnADFSAccountAllowsItsEWSHostOnly(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	account, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, adfsInput("ex"))
	require.NoError(t, err)
	tokens := application.NewTokenBook(store, vault, &fakeOAuth{}, clockAt(fixedNow))

	grant, err := application.NewAuthorizeAccount(store, tokens).Execute(ctx, account.ID())

	require.NoError(t, err)
	assert.True(t, grant.AllowsHost("mail.example.com"))
	assert.False(t, grant.AllowsHost("adfs.example.com"), "the AD FS authority is not an API host")
}

func TestAuthorizationReturnsAValidAccessTokenThroughTheBook(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	account, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, googleInput("g"))
	require.NoError(t, err)
	tokens := application.NewTokenBook(store, vault, &fakeOAuth{}, clockAt(fixedNow))
	require.NoError(t, tokens.Save(ctx, account.ID(), models.TokenSet{AccessToken: "a-1", RefreshToken: "r", ExpiresAt: fixedNow.Add(time.Hour)}))

	grant, err := application.NewAuthorizeAccount(store, tokens).Execute(ctx, account.ID())
	require.NoError(t, err)
	token, err := grant.AccessToken(ctx)

	require.NoError(t, err)
	assert.Equal(t, "a-1", token)
}

func TestAuthorizeRefusesPasswordAccountsAndUnknownIDs(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	ctx := context.Background()
	password, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, exchangePasswordInput("pw"))
	require.NoError(t, err)
	tokens := application.NewTokenBook(store, vault, &fakeOAuth{}, clockAt(fixedNow))
	authorize := application.NewAuthorizeAccount(store, tokens)

	_, err = authorize.Execute(ctx, password.ID())
	assert.ErrorIs(t, err, cerrors.ErrWrongAuth)

	_, err = authorize.Execute(ctx, "missing")
	assert.ErrorIs(t, err, cerrors.ErrAccountNotFound)
}
