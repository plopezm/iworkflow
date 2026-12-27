package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

func TestGetAccountReturnsTheAccountOrNotFound(t *testing.T) {
	store := newFakeStore()
	vault := newFakeVault()
	created := createOAuthAccount(t, store, vault, "gmail_work")

	got, err := application.NewGetAccount(store).Execute(context.Background(), created.ID())
	require.NoError(t, err)
	assert.Equal(t, "gmail_work", got.Alias())

	_, err = application.NewGetAccount(store).Execute(context.Background(), "missing")
	require.ErrorIs(t, err, cerrors.ErrAccountNotFound)
}

func TestAccountSecretsReturnsEveryStoredSecretForRedaction(t *testing.T) {
	store := newFakeStore()
	vault := newFakeVault()
	account := createOAuthAccount(t, store, vault, "gmail_work")
	require.NoError(t, vault.Put(context.Background(), account.ID(), outbound.SecretClientSecret, "app-secret-value"))
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	tokens := application.NewTokenBook(store, vault, &fakeOAuth{}, func() time.Time { return now })
	require.NoError(t, tokens.Save(context.Background(), account.ID(), models.TokenSet{
		AccessToken: "access-value", RefreshToken: "refresh-value", ExpiresAt: now.Add(time.Hour),
	}))

	got, err := application.NewAccountSecrets(vault, tokens).Execute(context.Background(), account.ID())
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"app-secret-value", "access-value", "refresh-value"}, got)
}

func TestAccountSecretsOfAnAccountWithoutSecretsIsEmpty(t *testing.T) {
	store := newFakeStore()
	vault := newFakeVault()
	account, err := models.NewAccount("acc-1", "mail_plain", models.KindExchange, models.AuthPassword, models.Settings{
		EWSURL: "https://mail.example.com/EWS/Exchange.asmx", UserName: "CORP\\bot",
	})
	require.NoError(t, err)
	require.NoError(t, store.Create(context.Background(), account))
	tokens := application.NewTokenBook(store, vault, &fakeOAuth{}, time.Now)

	got, err := application.NewAccountSecrets(vault, tokens).Execute(context.Background(), account.ID())
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestAccountSecretsFailsWhenTheSecretStoreIsUnavailable(t *testing.T) {
	store := newFakeStore()
	vault := newFakeVault()
	account := createOAuthAccount(t, store, vault, "gmail_work")
	vault.getErr = cerrors.ErrSecretStoreUnavailable
	tokens := application.NewTokenBook(store, vault, &fakeOAuth{}, time.Now)

	_, err := application.NewAccountSecrets(vault, tokens).Execute(context.Background(), account.ID())
	require.Error(t, err)
	assert.True(t, errors.Is(err, cerrors.ErrSecretStoreUnavailable))
}

// A bot catalog port value is a plain pair: the bot id and the name the screen shows.
func TestBotRefIsAPlainPair(t *testing.T) {
	ref := outbound.BotRef{ID: "bot-1", Name: "Ops"}
	assert.Equal(t, "bot-1", ref.ID)
	assert.Equal(t, "Ops", ref.Name)
}
