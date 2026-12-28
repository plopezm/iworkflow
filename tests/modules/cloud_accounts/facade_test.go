package cloud_accounts_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/cloud_accounts/application"
	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/facade"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/oauth/bearer"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/persistence"
)

// facadeVault is an in-memory secret vault for the provider tests. It never leaves the test process.
type facadeVault struct {
	mu     sync.Mutex
	items  map[string]string
	getErr error
}

func (v *facadeVault) Put(_ context.Context, accountID string, kind outbound.SecretKind, value string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.items[accountID+"/"+string(kind)] = value
	return nil
}

func (v *facadeVault) Get(_ context.Context, accountID string, kind outbound.SecretKind) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.getErr != nil {
		return "", v.getErr
	}
	value, ok := v.items[accountID+"/"+string(kind)]
	if !ok {
		return "", cerrors.ErrSecretNotFound
	}
	return value, nil
}

func (v *facadeVault) DeleteAccount(_ context.Context, accountID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	for key := range v.items {
		if len(key) > len(accountID) && key[:len(accountID)+1] == accountID+"/" {
			delete(v.items, key)
		}
	}
	return nil
}

func newMicrosoftFacadeAccount(t *testing.T, id string, alias string) models.Account {
	t.Helper()
	account, err := models.NewAccount(id, alias, models.KindMicrosoft, models.AuthOAuth, models.Settings{ClientID: "ms-client"})
	require.NoError(t, err)
	return account
}

// newFacadeProvider builds the provider over a migrated database, the in-memory vault and a token book that never
// refreshes: Open needs no token, only the account and the vault entries.
func newFacadeProvider(t *testing.T) (*persistence.AccountRepository, *facadeVault, *facade.Provider) {
	t.Helper()
	handle := dbtest.New(t)
	store := persistence.NewAccountRepository(handle)
	vault := &facadeVault{items: map[string]string{}}
	tokens := application.NewTokenBook(store, vault, &stubOAuth{}, time.Now)
	authorizer := bearer.NewAuthorizer(application.NewAuthorizeAccount(store, tokens), nil)
	credentials := application.NewPasswordCredentials(store, vault)
	return store, vault, facade.NewProvider(store, authorizer, credentials)
}

func TestOpenGmailReturnsMailAndDrive(t *testing.T) {
	store, _, provider := newFacadeProvider(t)
	require.NoError(t, store.Create(context.Background(), newGoogle(t, "acc-g", "gmail_work")))

	connection, err := provider.Open(context.Background(), "acc-g")
	require.NoError(t, err)
	assert.Equal(t, "gmail_work", connection.Account.Alias())
	assert.NotNil(t, connection.Mail)
	assert.NotNil(t, connection.Files)
}

func TestOpenOutlookReturnsMailAndOneDrive(t *testing.T) {
	store, _, provider := newFacadeProvider(t)
	require.NoError(t, store.Create(context.Background(), newMicrosoftFacadeAccount(t, "acc-m", "outlook_work")))

	connection, err := provider.Open(context.Background(), "acc-m")
	require.NoError(t, err)
	assert.NotNil(t, connection.Mail)
	assert.NotNil(t, connection.Files)
}

func TestOpenAnExchangeAccountHasMailButNoDrive(t *testing.T) {
	store, _, provider := newFacadeProvider(t)
	require.NoError(t, store.Create(context.Background(), newADFS(t, "acc-a", "exchange_adfs")))

	connection, err := provider.Open(context.Background(), "acc-a")
	require.NoError(t, err)
	assert.NotNil(t, connection.Mail)
	assert.Nil(t, connection.Files, "an Exchange server has no drive")
}

func TestOpenAPasswordAccountNeedsAStoredPassword(t *testing.T) {
	store, vault, provider := newFacadeProvider(t)
	require.NoError(t, store.Create(context.Background(), newExchangePassword(t, "acc-p", "exchange_pwd")))

	_, err := provider.Open(context.Background(), "acc-p")
	require.ErrorIs(t, err, cerrors.ErrNotConnected)

	require.NoError(t, vault.Put(context.Background(), "acc-p", outbound.SecretPassword, "s3cret-value"))
	connection, err := provider.Open(context.Background(), "acc-p")
	require.NoError(t, err)
	assert.NotNil(t, connection.Mail)
	assert.Nil(t, connection.Files)
}

func TestOpenAnUnknownAccountIsNotFound(t *testing.T) {
	_, _, provider := newFacadeProvider(t)

	_, err := provider.Open(context.Background(), "missing")
	require.ErrorIs(t, err, cerrors.ErrAccountNotFound)
}
