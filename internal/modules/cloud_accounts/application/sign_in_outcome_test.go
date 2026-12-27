package application_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// connectedOAuthAccount is an OAuth account whose sign-in already completed: its token is in the vault and it is connected.
func connectedOAuthAccount(t *testing.T, store *fakeStore, vault *fakeVault, tokens *application.TokenBook) models.Account {
	t.Helper()
	ctx := context.Background()
	account := createOAuthAccount(t, store, vault, "g")
	require.NoError(t, tokens.Save(ctx, account.ID(), models.TokenSet{AccessToken: "a-kept", RefreshToken: "r-kept", ExpiresAt: fixedNow.Add(time.Hour)}))
	require.NoError(t, store.SetConnection(ctx, account.ID(), true, ""))
	return account
}

func TestFailedSignInKeepsAnAlreadyConnectedAccountConnectedAndItsTokens(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"timeout", cerrors.ErrOAuthTimeout, "the sign-in timed out, connect the account again"},
		{"abandoned", fmt.Errorf("%w: the browser closed the sign-in", cerrors.ErrOAuthRejected), "the sign-in was not completed, connect the account again"},
		{"keyring", cerrors.ErrKeyringUnavailable, "the system keyring is locked or unavailable, unlock it and connect again"},
		{"other", errors.New("body leaked code=TOP-SECRET-CODE"), "the sign-in failed, connect the account again"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			store, vault := newFakeStore(), newFakeVault()
			oauth := &fakeOAuth{authURL: "https://x"}
			tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
			account := connectedOAuthAccount(t, store, vault, tokens)
			storedBefore, err := vault.Get(ctx, account.ID(), outbound.SecretToken)
			require.NoError(t, err)
			_, err = application.NewStartConnect(store, vault, tokens, oauth).Execute(ctx, account.ID())
			require.NoError(t, err)

			oauth.completions[0](models.TokenSet{}, tc.err)

			got := mustGet(t, store, account.ID())
			assert.True(t, got.Connected(), "an account that was connected stays connected")
			assert.Equal(t, tc.want, got.LastError())
			assert.NotContains(t, got.LastError(), "TOP-SECRET-CODE")
			storedAfter, err := vault.Get(ctx, account.ID(), outbound.SecretToken)
			require.NoError(t, err)
			assert.Equal(t, storedBefore, storedAfter, "the stored tokens are untouched")
		})
	}
}

func TestSignInWhoseTokenCannotBeStoredKeepsAnAlreadyConnectedAccountConnected(t *testing.T) {
	ctx := context.Background()
	store, vault := newFakeStore(), newFakeVault()
	oauth := &fakeOAuth{authURL: "https://x"}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	account := connectedOAuthAccount(t, store, vault, tokens)
	storedBefore, err := vault.Get(ctx, account.ID(), outbound.SecretToken)
	require.NoError(t, err)
	_, err = application.NewStartConnect(store, vault, tokens, oauth).Execute(ctx, account.ID())
	require.NoError(t, err)
	vault.putErr = cerrors.ErrKeyringUnavailable

	oauth.completions[0](models.TokenSet{AccessToken: "a-new", RefreshToken: "r-new", ExpiresAt: fixedNow.Add(time.Hour)}, nil)

	got := mustGet(t, store, account.ID())
	assert.True(t, got.Connected(), "a sign-in that could not store its token does not disconnect the account")
	assert.Equal(t, "the system keyring is locked or unavailable, unlock it and connect again", got.LastError())
	storedAfter, err := vault.Get(ctx, account.ID(), outbound.SecretToken)
	require.NoError(t, err)
	assert.Equal(t, storedBefore, storedAfter, "the stored tokens are untouched")
}
