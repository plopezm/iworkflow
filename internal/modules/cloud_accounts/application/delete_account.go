package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// DeleteAccount removes an account, its bot assignment and every secret in the keyring.
type DeleteAccount struct {
	store  outbound.AccountStore
	vault  outbound.SecretVault
	tokens *TokenBook
}

// NewDeleteAccount builds the use case.
func NewDeleteAccount(store outbound.AccountStore, vault outbound.SecretVault, tokens *TokenBook) *DeleteAccount {
	return &DeleteAccount{store: store, vault: vault, tokens: tokens}
}

// Execute deletes the vault entries first, so a failure leaves the account in place to retry and never leaves a
// secret without an account. It fails with errors.ErrAccountNotFound for an unknown id.
func (d *DeleteAccount) Execute(ctx context.Context, accountID string) error {
	// The account's lock keeps a token or password write from landing between the removal of the secrets and the account.
	lock := d.tokens.secretLock(accountID)
	lock.Lock()
	defer lock.Unlock()
	if _, err := d.store.Get(ctx, accountID); err != nil {
		return fmt.Errorf("read account: %w", err)
	}
	if err := d.vault.DeleteAccount(ctx, accountID); err != nil {
		return fmt.Errorf("delete secrets: %w", err)
	}
	d.tokens.Forget(accountID)
	if err := d.store.Delete(ctx, accountID); err != nil {
		return fmt.Errorf("delete account: %w", err)
	}
	return nil
}
