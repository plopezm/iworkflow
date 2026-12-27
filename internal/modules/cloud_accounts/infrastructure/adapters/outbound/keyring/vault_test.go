package keyring_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	zkeyring "github.com/zalando/go-keyring"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/keyring"
)

func TestPutAndGetRoundTripThroughTheSystemKeyring(t *testing.T) {
	zkeyring.MockInit()
	vault := keyring.NewVault()
	ctx := context.Background()

	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretToken, `{"access_token":"a"}`))
	got, err := vault.Get(ctx, "acc-1", outbound.SecretToken)

	require.NoError(t, err)
	assert.Equal(t, `{"access_token":"a"}`, got)
}

func TestTenKiBSecretRoundTripsThroughTheKeyringAndIsDeletedWithTheAccount(t *testing.T) {
	zkeyring.MockInit()
	vault := keyring.NewVault()
	ctx := context.Background()
	secret := strings.Repeat("0123456789abcdef", 640) // 10 KiB

	require.NoError(t, vault.Put(ctx, "acc-big", outbound.SecretToken, secret))
	got, err := vault.Get(ctx, "acc-big", outbound.SecretToken)
	require.NoError(t, err)
	assert.True(t, got == secret, "the 10 KiB secret comes back whole")

	require.NoError(t, vault.Put(ctx, "acc-big", outbound.SecretToken, "short"), "overwriting a split secret works")
	got, err = vault.Get(ctx, "acc-big", outbound.SecretToken)
	require.NoError(t, err)
	assert.Equal(t, "short", got)

	require.NoError(t, vault.Put(ctx, "acc-big", outbound.SecretToken, secret))
	require.NoError(t, vault.DeleteAccount(ctx, "acc-big"))
	_, err = vault.Get(ctx, "acc-big", outbound.SecretToken)
	assert.ErrorIs(t, err, cerrors.ErrSecretNotFound, "deleting the account removes the parts too")
}

func TestSecretsAreSeparatedByAccountAndKind(t *testing.T) {
	zkeyring.MockInit()
	vault := keyring.NewVault()
	ctx := context.Background()
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretClientSecret, "client"))
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretToken, "token"))
	require.NoError(t, vault.Put(ctx, "acc-2", outbound.SecretToken, "other"))

	client, err := vault.Get(ctx, "acc-1", outbound.SecretClientSecret)
	require.NoError(t, err)
	token, err := vault.Get(ctx, "acc-1", outbound.SecretToken)
	require.NoError(t, err)

	assert.Equal(t, "client", client)
	assert.Equal(t, "token", token)
}

func TestGetAMissingSecretReportsNotFound(t *testing.T) {
	zkeyring.MockInit()
	_, err := keyring.NewVault().Get(context.Background(), "acc-9", outbound.SecretPassword)
	assert.ErrorIs(t, err, cerrors.ErrSecretNotFound)
}

func TestPutRefusesAnEmptyValue(t *testing.T) {
	zkeyring.MockInit()
	err := keyring.NewVault().Put(context.Background(), "acc-1", outbound.SecretPassword, "")
	assert.ErrorIs(t, err, cerrors.ErrInvalidAccount)
}

func TestDeleteAccountRemovesEverySecretAndToleratesMissingOnes(t *testing.T) {
	zkeyring.MockInit()
	vault := keyring.NewVault()
	ctx := context.Background()
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretClientSecret, "c"))
	require.NoError(t, vault.Put(ctx, "acc-1", outbound.SecretToken, "t"))
	require.NoError(t, vault.Put(ctx, "acc-2", outbound.SecretToken, "keep"))

	require.NoError(t, vault.DeleteAccount(ctx, "acc-1"), "password was never stored, which is fine")

	_, err := vault.Get(ctx, "acc-1", outbound.SecretClientSecret)
	assert.ErrorIs(t, err, cerrors.ErrSecretNotFound)
	_, err = vault.Get(ctx, "acc-1", outbound.SecretToken)
	assert.ErrorIs(t, err, cerrors.ErrSecretNotFound)
	kept, err := vault.Get(ctx, "acc-2", outbound.SecretToken)
	require.NoError(t, err)
	assert.Equal(t, "keep", kept, "other accounts are untouched")
}

func TestMissingKeyringFailsClearlyWithoutAnyFallback(t *testing.T) {
	const secret = "the-very-secret-password"
	zkeyring.MockInitWithError(errors.New("The name org.freedesktop.secrets was not provided by any .service files"))
	t.Cleanup(zkeyring.MockInit)
	vault := keyring.NewVault()
	ctx := context.Background()

	err := vault.Put(ctx, "acc-1", outbound.SecretPassword, secret)
	require.Error(t, err)
	assert.ErrorIs(t, err, cerrors.ErrKeyringUnavailable)
	assert.NotContains(t, err.Error(), secret)

	_, err = vault.Get(ctx, "acc-1", outbound.SecretPassword)
	assert.ErrorIs(t, err, cerrors.ErrKeyringUnavailable, "a broken keyring is not a missing secret")
	assert.NotErrorIs(t, err, cerrors.ErrSecretNotFound)
	assert.True(t, strings.Contains(cerrors.ErrKeyringUnavailable.Error(), "unlock"), "the message tells the user what to do")
}

func TestCancelledContextStopsAKeyringCall(t *testing.T) {
	zkeyring.MockInit()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := keyring.NewVault().Put(ctx, "acc-1", outbound.SecretToken, "t")

	assert.ErrorIs(t, err, context.Canceled)
}
