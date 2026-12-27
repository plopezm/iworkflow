package application

import (
	"context"
	"fmt"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// maxPasswordBytes caps the password of an Exchange account.
const maxPasswordBytes int = 1024

// SetExchangePassword stores the password of a password-mode Exchange account in the vault and marks it connected. No
// network call is made here: the first use reports a refused password.
type SetExchangePassword struct {
	store  outbound.AccountStore
	vault  outbound.SecretVault
	tokens *TokenBook
}

// NewSetExchangePassword builds the use case. The token book owns the per-account lock that keeps a password write and a
// deletion of the same account apart.
func NewSetExchangePassword(store outbound.AccountStore, vault outbound.SecretVault, tokens *TokenBook) *SetExchangePassword {
	return &SetExchangePassword{store: store, vault: vault, tokens: tokens}
}

// Execute stores the password. It fails with errors.ErrWrongAuth for any account that is not Exchange with password.
func (s *SetExchangePassword) Execute(ctx context.Context, accountID string, password string) error {
	// The account's lock keeps this write apart from a deletion of the same account: a password stored after the deletion
	// would outlive its account in the keyring.
	lock := s.tokens.secretLock(accountID)
	lock.Lock()
	defer lock.Unlock()
	account, err := s.store.Get(ctx, accountID)
	if err != nil {
		return fmt.Errorf("read account: %w", err)
	}
	if account.Kind() != models.KindExchange || account.Auth() != models.AuthPassword {
		return cerrors.ErrWrongAuth
	}
	if err := validateSecret("the password", password, maxPasswordBytes); err != nil {
		return fmt.Errorf("validate password: %w", err)
	}
	if err := s.vault.Put(ctx, accountID, outbound.SecretPassword, password); err != nil {
		return fmt.Errorf("store the password: %w", err)
	}
	if err := s.store.SetConnection(ctx, accountID, true, ""); err != nil {
		return fmt.Errorf("mark connected: %w", err)
	}
	return nil
}
