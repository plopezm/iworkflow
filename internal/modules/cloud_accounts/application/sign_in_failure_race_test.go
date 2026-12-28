package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

// refusedOnRead stands for a refresh that the provider refuses at the same time as a sign-in fails. The refusal lands on the
// first store call the failed sign-in makes after arming: after its read, or before its write, whichever comes first.
type refusedOnRead struct {
	*fakeStore
	armed bool
}

// refuse records the refusal once, as a concurrent refresh would.
func (s *refusedOnRead) refuse(ctx context.Context, id string) {
	if s.armed {
		s.armed = false
		_ = s.fakeStore.SetConnection(ctx, id, false, "the provider refused the sign-in, connect the account again")
	}
}

func (s *refusedOnRead) Get(ctx context.Context, id string) (models.Account, error) {
	account, err := s.fakeStore.Get(ctx, id)
	s.refuse(ctx, id)
	return account, err
}

func (s *refusedOnRead) SetConnection(ctx context.Context, id string, connected bool, lastError string) error {
	s.refuse(ctx, id)
	return s.fakeStore.SetConnection(ctx, id, connected, lastError)
}

func (s *refusedOnRead) SetLastError(ctx context.Context, id string, lastError string) error {
	s.refuse(ctx, id)
	return s.fakeStore.SetLastError(ctx, id, lastError)
}

// A failed sign-in writes only its safe message: it never writes back a connection state it read earlier, so a refusal that
// lands meanwhile keeps the account disconnected.
func TestFailedSignInDoesNotRevertAConcurrentRefusal(t *testing.T) {
	ctx := context.Background()
	inner, vault := newFakeStore(), newFakeVault()
	oauth := &fakeOAuth{authURL: "https://x"}
	tokens := application.NewTokenBook(inner, vault, oauth, clockAt(fixedNow))
	account := connectedOAuthAccount(t, inner, vault, tokens)
	store := &refusedOnRead{fakeStore: inner}
	_, err := application.NewStartConnect(store, vault, tokens, oauth).Execute(ctx, account.ID())
	require.NoError(t, err)
	store.armed = true

	oauth.completions[0](models.TokenSet{}, cerrors.ErrOAuthTimeout)

	got := mustGet(t, inner, account.ID())
	assert.False(t, got.Connected(), "a failed sign-in does not undo the refusal of a concurrent refresh")
	assert.Equal(t, "the sign-in timed out, connect the account again", got.LastError())
}
