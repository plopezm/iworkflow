package application_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

// blockingRefresh returns a refresh that announces when it starts and waits for release before it answers with the
// given outcome. It stands for a refresh of the old grant that is still in flight.
func blockingRefresh(entered chan struct{}, release chan struct{}, outcome func() (models.TokenSet, error)) func(context.Context, models.Account, string, string) (models.TokenSet, error) {
	var once sync.Once
	return func(context.Context, models.Account, string, string) (models.TokenSet, error) {
		once.Do(func() { close(entered) })
		<-release
		return outcome()
	}
}

// startRefreshWhileSignInCompletes runs AccessToken on an expired token, lets its refresh start, then saves a new
// sign-in for the same account before the refresh finishes. It returns the account id, the token the caller got and its error.
func startRefreshWhileSignInCompletes(t *testing.T, store *fakeStore, vault *fakeVault, oauth *fakeOAuth, entered chan struct{}, release chan struct{}) (string, string, error) {
	t.Helper()
	ctx := context.Background()
	account := createOAuthAccount(t, store, vault, "g")
	require.NoError(t, store.SetConnection(ctx, account.ID(), true, ""))
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	require.NoError(t, tokens.Save(ctx, account.ID(), models.TokenSet{AccessToken: "a-old", RefreshToken: "r-old", ExpiresAt: fixedNow.Add(-time.Minute)}))

	type result struct {
		token string
		err   error
	}
	done := make(chan result, 1)
	go func() {
		token, err := tokens.AccessToken(ctx, account)
		done <- result{token: token, err: err}
	}()
	waitStarted(t, entered)

	// The user signs in again while the refresh of the old grant is still in flight.
	require.NoError(t, tokens.Save(ctx, account.ID(), models.TokenSet{AccessToken: "a-signin", RefreshToken: "r-signin", ExpiresAt: fixedNow.Add(time.Hour)}))
	close(release)

	select {
	case got := <-done:
		return account.ID(), got.token, got.err
	case <-time.After(5 * time.Second):
		t.Fatal("the refresh did not finish")
		return "", "", nil
	}
}

func TestLateRefreshDoesNotOverwriteASignInThatCompletedMeanwhile(t *testing.T) {
	ctx := context.Background()
	store, vault := newFakeStore(), newFakeVault()
	entered, release := make(chan struct{}), make(chan struct{})
	oauth := &fakeOAuth{refresh: blockingRefresh(entered, release, func() (models.TokenSet, error) {
		return models.TokenSet{AccessToken: "a-old-refreshed", RefreshToken: "r-old-rotated", ExpiresAt: fixedNow.Add(time.Hour)}, nil
	})}

	accountID, token, err := startRefreshWhileSignInCompletes(t, store, vault, oauth, entered, release)

	require.NoError(t, err)
	assert.Equal(t, "a-signin", token, "the caller gets the token of the newer sign-in")
	loaded, err := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow)).Load(ctx, accountID)
	require.NoError(t, err)
	assert.Equal(t, "r-signin", loaded.RefreshToken, "the vault keeps the sign-in tokens")
	assert.Equal(t, "a-signin", loaded.AccessToken)
}

func TestLateRefusalDoesNotDisconnectAnAccountThatSignedInMeanwhile(t *testing.T) {
	ctx := context.Background()
	store, vault := newFakeStore(), newFakeVault()
	entered, release := make(chan struct{}), make(chan struct{})
	oauth := &fakeOAuth{refresh: blockingRefresh(entered, release, func() (models.TokenSet, error) {
		return models.TokenSet{}, cerrors.ErrUnauthorized
	})}

	accountID, token, err := startRefreshWhileSignInCompletes(t, store, vault, oauth, entered, release)

	require.NoError(t, err, "a refusal of a superseded grant is not reported to the caller")
	assert.Equal(t, "a-signin", token)
	account := mustGet(t, store, accountID)
	assert.True(t, account.Connected(), "the account reconnected meanwhile stays connected")
	assert.Empty(t, account.LastError())
	loaded, err := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow)).Load(ctx, account.ID())
	require.NoError(t, err)
	assert.Equal(t, "r-signin", loaded.RefreshToken, "the sign-in tokens are not forgotten")
}
