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
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// gatedVault holds the first write of one kind until release is closed, so a test can run another call while that write
// is in flight. entered is closed when the write starts.
type gatedVault struct {
	*fakeVault
	kind    outbound.SecretKind
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func newGatedVault(kind outbound.SecretKind) *gatedVault {
	return &gatedVault{fakeVault: newFakeVault(), kind: kind, entered: make(chan struct{}), release: make(chan struct{})}
}

func (g *gatedVault) Put(ctx context.Context, accountID string, kind outbound.SecretKind, value string) error {
	if kind == g.kind {
		g.once.Do(func() {
			close(g.entered)
			<-g.release
		})
	}
	return g.fakeVault.Put(ctx, accountID, kind, value)
}

// passwordBook is the token book the password use case shares with the deletion, over a fake OAuth client.
func passwordBook(store *fakeStore, vault outbound.SecretVault) *application.TokenBook {
	return application.NewTokenBook(store, vault, &fakeOAuth{}, clockAt(fixedNow))
}

// waitRace waits for a racing call, failing the test instead of hanging when it never finishes.
func waitRace(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("the racing call did not finish")
		return nil
	}
}

func waitStarted(t *testing.T, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the write did not start")
	}
}

func TestRefreshThatFinishesAfterTheAccountWasDeletedStoresNoToken(t *testing.T) {
	ctx := context.Background()
	store, vault := newFakeStore(), newFakeVault()
	account := createOAuthAccount(t, store, vault, "g")
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	oauth := &fakeOAuth{refresh: func(context.Context, models.Account, string, string) (models.TokenSet, error) {
		once.Do(func() { close(started) })
		<-release
		return models.TokenSet{AccessToken: "a-new", RefreshToken: "r-new", ExpiresAt: fixedNow.Add(time.Hour)}, nil
	}}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	require.NoError(t, tokens.Save(ctx, account.ID(), models.TokenSet{AccessToken: "a-old", RefreshToken: "r-old", ExpiresAt: fixedNow.Add(-time.Hour)}))

	done := make(chan error, 1)
	go func() {
		_, err := tokens.AccessToken(ctx, account)
		done <- err
	}()
	waitStarted(t, started)
	require.NoError(t, application.NewDeleteAccount(store, vault, tokens).Execute(ctx, account.ID()))
	close(release)

	require.Error(t, waitRace(t, done), "the refresh of a deleted account fails")
	assert.NotContains(t, vault.Kinds(account.ID()), outbound.SecretToken, "the refresh that finished late stores no token")
	_, err := tokens.Load(ctx, account.ID())
	assert.ErrorIs(t, err, cerrors.ErrNotConnected, "and the cache holds no token for it either")
}

func TestPasswordSetRacingADeleteLeavesNoPasswordBehind(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	vault := newGatedVault(outbound.SecretPassword)
	created, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, exchangePasswordInput("ex"))
	require.NoError(t, err)
	tokens := passwordBook(store, vault)
	set := application.NewSetExchangePassword(store, vault, tokens)
	del := application.NewDeleteAccount(store, vault, tokens)

	setDone := make(chan error, 1)
	go func() { setDone <- set.Execute(ctx, created.ID(), "p@ss-word") }()
	waitStarted(t, vault.entered)
	delDone := make(chan error, 1)
	go func() { delDone <- del.Execute(ctx, created.ID()) }()
	time.Sleep(50 * time.Millisecond)
	close(vault.release)

	require.NoError(t, waitRace(t, setDone))
	require.NoError(t, waitRace(t, delDone))
	assert.NotContains(t, vault.Kinds(created.ID()), outbound.SecretPassword, "the password written during the deletion is removed too")
	_, err = store.Get(ctx, created.ID())
	assert.ErrorIs(t, err, cerrors.ErrAccountNotFound)
}

func TestSignInCompletingWhileTheAccountIsDeletedLeavesNoToken(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	vault := newGatedVault(outbound.SecretToken)
	account, err := application.NewCreateAccount(store, vault, sequenceIDs()).Execute(ctx, googleInput("g"))
	require.NoError(t, err)
	oauth := &fakeOAuth{authURL: "https://x"}
	tokens := application.NewTokenBook(store, vault, oauth, clockAt(fixedNow))
	_, err = application.NewStartConnect(store, vault, tokens, oauth).Execute(ctx, account.ID())
	require.NoError(t, err)
	complete := oauth.completions[0]

	completed := make(chan error, 1)
	go func() {
		complete(models.TokenSet{AccessToken: "a", RefreshToken: "r", ExpiresAt: fixedNow.Add(time.Hour)}, nil)
		completed <- nil
	}()
	waitStarted(t, vault.entered)
	delDone := make(chan error, 1)
	go func() { delDone <- application.NewDeleteAccount(store, vault, tokens).Execute(ctx, account.ID()) }()
	time.Sleep(50 * time.Millisecond)
	close(vault.release)

	require.NoError(t, waitRace(t, completed))
	require.NoError(t, waitRace(t, delDone))
	assert.NotContains(t, vault.Kinds(account.ID()), outbound.SecretToken, "a sign-in that finishes during the deletion leaves no token")
}
