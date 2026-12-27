package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/application"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// cancellingStore refuses a delete on a cancelled context, as the database does.
type cancellingStore struct{ *fakeStore }

func (s cancellingStore) Delete(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.fakeStore.Delete(ctx, id)
}

type cancellingVault struct {
	*fakeVault
	cancel context.CancelFunc
}

func (v cancellingVault) Put(ctx context.Context, _ string, _ outbound.SecretKind, _ string) error {
	v.cancel()
	return ctx.Err()
}

func TestCreateAccountRemovesTheAccountWhenTheRequestIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := newFakeStore()
	input := googleInput("work_mail")
	input.ClientSecret = "secret"

	_, err := application.NewCreateAccount(cancellingStore{fakeStore: store}, cancellingVault{fakeVault: newFakeVault(), cancel: cancel}, sequenceIDs()).Execute(ctx, input)

	require.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, store.accounts)
}
