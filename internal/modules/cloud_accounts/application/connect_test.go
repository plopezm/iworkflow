package application_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

var fixedNow = time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

func clockAt(t time.Time) application.Clock { return func() time.Time { return t } }

// createOAuthAccount adds a Google account and returns it.
func createOAuthAccount(t *testing.T, store *fakeStore, vault *fakeVault, alias string) models.Account {
	t.Helper()
	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(context.Background(), googleInput(alias))
	require.NoError(t, err)
	return created
}

func TestStartConnectReturnsTheURLAndUsesTheStoredClientSecret(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	account := createOAuthAccount(t, store, vault, "g")
	require.NoError(t, vault.Put(context.Background(), account.ID(), outbound.SecretClientSecret, "app-secret"))
	oauth := &fakeOAuth{authURL: "https://accounts.example.test/auth?x=1"}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))

	url, err := application.NewStartConnect(store, vault, tokens, oauth).Execute(context.Background(), account.ID())

	require.NoError(t, err)
	assert.Equal(t, "https://accounts.example.test/auth?x=1", url)
	assert.Equal(t, "app-secret", oauth.lastSecret)
	assert.False(t, mustGet(t, store, account.ID()).Connected(), "connected only when the sign-in completes")
}

func TestStartConnectRefusesPasswordAccounts(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	account, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(context.Background(), exchangePasswordInput("ex"))
	require.NoError(t, err)
	oauth := &fakeOAuth{}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))

	_, err = application.NewStartConnect(store, vault, tokens, oauth).Execute(context.Background(), account.ID())

	assert.ErrorIs(t, err, cerrors.ErrWrongAuth)
	assert.Equal(t, 0, oauth.authCalls)
}

func TestStartConnectFailsBeforeOpeningAFlowWhenTheSecretStoreIsLocked(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	account := createOAuthAccount(t, store, vault, "g")
	vault.getErr = cerrors.ErrSecretStoreUnavailable
	oauth := &fakeOAuth{authURL: "https://x"}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))

	_, err := application.NewStartConnect(store, vault, tokens, oauth).Execute(context.Background(), account.ID())

	assert.ErrorIs(t, err, cerrors.ErrSecretStoreUnavailable)
	assert.Equal(t, 0, oauth.authCalls)
}

func TestCompletedSignInStoresTheTokenInTheVaultAndMarksTheAccountConnected(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	account := createOAuthAccount(t, store, vault, "g")
	oauth := &fakeOAuth{authURL: "https://x"}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	_, err := application.NewStartConnect(store, vault, tokens, oauth).Execute(context.Background(), account.ID())
	require.NoError(t, err)
	require.Len(t, oauth.completions, 1)

	oauth.completions[0](models.TokenSet{AccessToken: "access-1", RefreshToken: "refresh-1", ExpiresAt: fixedNow.Add(time.Hour)}, nil)

	got := mustGet(t, store, account.ID())
	assert.True(t, got.Connected())
	assert.Empty(t, got.LastError())
	assert.Equal(t, []outbound.SecretKind{outbound.SecretToken}, vault.Kinds(account.ID()))
	assert.NotContains(t, fmt.Sprintf("%+v", got), "access-1")

	// A fresh book reads the token back from the vault, proving it was persisted.
	fresh := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	loaded, err := fresh.Load(context.Background(), account.ID())
	require.NoError(t, err)
	assert.Equal(t, "refresh-1", loaded.RefreshToken)
}

func TestFailedSignInRecordsASafeMessageWithoutAnySecret(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"timeout", cerrors.ErrOAuthTimeout, "the sign-in timed out, connect the account again"},
		{"rejected", fmt.Errorf("%w: token endpoint answered 400", cerrors.ErrOAuthRejected), "the sign-in was not completed, connect the account again"},
		{"secret store", cerrors.ErrSecretStoreUnavailable, "the secret store is unavailable, connect the account again"},
		{"other", errors.New("body leaked code=TOP-SECRET-CODE"), "the sign-in failed, connect the account again"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, vault := newFakeStore(), newFakeVault()
			account := createOAuthAccount(t, store, vault, "g")
			oauth := &fakeOAuth{authURL: "https://x"}
			tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
			_, err := application.NewStartConnect(store, vault, tokens, oauth).Execute(context.Background(), account.ID())
			require.NoError(t, err)

			oauth.completions[0](models.TokenSet{}, tc.err)

			got := mustGet(t, store, account.ID())
			assert.False(t, got.Connected())
			assert.Equal(t, tc.want, got.LastError())
			assert.NotContains(t, got.LastError(), "TOP-SECRET-CODE")
		})
	}
}

func TestSignInThatEndsAfterTheAccountWasDeletedLeavesNoSecret(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	account := createOAuthAccount(t, store, vault, "g")
	oauth := &fakeOAuth{authURL: "https://x"}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	_, err := application.NewStartConnect(store, vault, tokens, oauth).Execute(context.Background(), account.ID())
	require.NoError(t, err)
	require.NoError(t, application.NewDeleteAccount(store, vault, tokens).Execute(context.Background(), account.ID()))

	oauth.completions[0](models.TokenSet{AccessToken: "a", RefreshToken: "r", ExpiresAt: fixedNow.Add(time.Hour)}, nil)

	assert.Empty(t, vault.Kinds(account.ID()), "no token survives an account that no longer exists")
}

func TestTokenBookReturnsTheCachedTokenWhileItIsValid(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	account := createOAuthAccount(t, store, vault, "g")
	oauth := &fakeOAuth{}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	require.NoError(t, tokens.Save(context.Background(), account.ID(), models.TokenSet{AccessToken: "a1", RefreshToken: "r1", ExpiresAt: fixedNow.Add(time.Hour)}))

	got, err := tokens.AccessToken(context.Background(), account)

	require.NoError(t, err)
	assert.Equal(t, "a1", got)
	assert.Equal(t, 0, oauth.refreshCount())
}

func TestTokenBookRefreshesOnceForConcurrentCallersAndPersistsTheRotatedToken(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	account := createOAuthAccount(t, store, vault, "g")
	release := make(chan struct{})
	oauth := &fakeOAuth{refresh: func(_ context.Context, _ models.Account, _ string, refreshToken string) (models.TokenSet, error) {
		<-release
		if refreshToken != "r-old" {
			return models.TokenSet{}, fmt.Errorf("unexpected refresh token")
		}
		return models.TokenSet{AccessToken: "a-new", RefreshToken: "r-rotated", ExpiresAt: fixedNow.Add(time.Hour)}, nil
	}}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	require.NoError(t, tokens.Save(context.Background(), account.ID(), models.TokenSet{AccessToken: "a-old", RefreshToken: "r-old", ExpiresAt: fixedNow.Add(-time.Hour)}))

	var wg sync.WaitGroup
	var failures atomic.Int32
	results := make([]string, 8)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			token, err := tokens.AccessToken(context.Background(), account)
			if err != nil {
				failures.Add(1)
				return
			}
			results[i] = token
		}(i)
	}
	close(release)
	wg.Wait()

	assert.Equal(t, int32(0), failures.Load())
	assert.Equal(t, 1, oauth.refreshCount(), "one refresh for the whole account")
	for _, token := range results {
		assert.Equal(t, "a-new", token)
	}
	fresh := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	loaded, err := fresh.Load(context.Background(), account.ID())
	require.NoError(t, err)
	assert.Equal(t, "r-rotated", loaded.RefreshToken, "the rotated refresh token is persisted")
}

func TestTokenBookKeepsTheRefreshTokenWhenTheProviderDoesNotRotateIt(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	account := createOAuthAccount(t, store, vault, "g")
	oauth := &fakeOAuth{refresh: func(context.Context, models.Account, string, string) (models.TokenSet, error) {
		return models.TokenSet{AccessToken: "a-new", ExpiresAt: fixedNow.Add(time.Hour)}, nil
	}}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	require.NoError(t, tokens.Save(context.Background(), account.ID(), models.TokenSet{AccessToken: "a", RefreshToken: "r-keep", ExpiresAt: fixedNow.Add(-time.Minute)}))

	_, err := tokens.AccessToken(context.Background(), account)
	require.NoError(t, err)

	loaded, err := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow)).Load(context.Background(), account.ID())
	require.NoError(t, err)
	assert.Equal(t, "r-keep", loaded.RefreshToken)
}

func TestRefusedRefreshReturnsUnauthorizedAndMarksTheAccountDisconnected(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	account := createOAuthAccount(t, store, vault, "g")
	require.NoError(t, store.SetConnection(context.Background(), account.ID(), true, ""))
	oauth := &fakeOAuth{refresh: func(context.Context, models.Account, string, string) (models.TokenSet, error) {
		return models.TokenSet{}, cerrors.ErrUnauthorized
	}}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	require.NoError(t, tokens.Save(context.Background(), account.ID(), models.TokenSet{AccessToken: "a", RefreshToken: "r", ExpiresAt: fixedNow.Add(-time.Minute)}))

	_, err := tokens.AccessToken(context.Background(), account)

	assert.ErrorIs(t, err, cerrors.ErrUnauthorized)
	got := mustGet(t, store, account.ID())
	assert.False(t, got.Connected())
	assert.NotEmpty(t, got.LastError())
}

func TestTokenBookWithoutATokenReportsNotConnected(t *testing.T) {
	store, vault := newFakeStore(), newFakeVault()
	account := createOAuthAccount(t, store, vault, "g")
	tokens := application.NewTokenBook(store, vault, &fakeOAuth{}, clockAt(fixedNow))

	_, err := tokens.AccessToken(context.Background(), account)

	assert.ErrorIs(t, err, cerrors.ErrNotConnected)
}
