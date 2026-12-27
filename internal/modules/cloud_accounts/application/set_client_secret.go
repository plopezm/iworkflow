package application

import (
	"context"
	"fmt"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// SetClientSecret stores or replaces the client secret of an OAuth account in the vault, for an account whose creation took
// none. No network call is made here.
type SetClientSecret struct {
	store  outbound.AccountStore
	vault  outbound.SecretVault
	tokens *TokenBook
}

// NewSetClientSecret builds the use case; the token book owns the per-account lock shared with deletions.
func NewSetClientSecret(store outbound.AccountStore, vault outbound.SecretVault, tokens *TokenBook) *SetClientSecret {
	return &SetClientSecret{store: store, vault: vault, tokens: tokens}
}

// Execute stores the client secret. It fails with errors.ErrWrongAuth for any account that is not OAuth.
func (s *SetClientSecret) Execute(ctx context.Context, accountID string, secret string) error {
	lock := s.tokens.secretLock(accountID)
	lock.Lock()
	defer lock.Unlock()
	account, err := s.store.Get(ctx, accountID)
	if err != nil {
		return fmt.Errorf("read account: %w", err)
	}
	if account.Auth() != models.AuthOAuth {
		return cerrors.ErrWrongAuth
	}
	if err := validateSecret("the client secret", secret, maxClientSecretBytes); err != nil {
		return fmt.Errorf("validate client secret: %w", err)
	}
	if err := s.vault.Put(ctx, accountID, outbound.SecretClientSecret, secret); err != nil {
		return fmt.Errorf("store the client secret: %w", err)
	}
	return nil
}
