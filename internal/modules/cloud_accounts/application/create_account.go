package application

import (
	"context"
	"fmt"
	"strings"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// maxClientSecretBytes caps an OAuth application secret.
const maxClientSecretBytes int = 4096

// CreateAccountInput is what the user enters to add an account.
type CreateAccountInput struct {
	Alias    string
	Kind     models.Kind
	Auth     models.Auth
	Settings models.Settings
	// ClientSecret is the OAuth application secret, optional for providers that do not need one. Never a password.
	ClientSecret string
}

// CreateAccount adds an account with no bots, not connected. The client secret goes to the vault, never to the store.
type CreateAccount struct {
	store outbound.AccountStore
	vault outbound.SecretVault
	newID NewID
}

// NewCreateAccount builds the use case.
func NewCreateAccount(store outbound.AccountStore, vault outbound.SecretVault, newID NewID) *CreateAccount {
	return &CreateAccount{store: store, vault: vault, newID: newID}
}

// Execute validates the input, stores the client secret in the vault and then the account. A failed store removes the
// secret again.
func (c *CreateAccount) Execute(ctx context.Context, input CreateAccountInput) (models.Account, error) {
	id, err := c.newID()
	if err != nil {
		return models.Account{}, fmt.Errorf("new account id: %w", err)
	}
	account, err := models.NewAccount(id, input.Alias, input.Kind, input.Auth, input.Settings)
	if err != nil {
		return models.Account{}, fmt.Errorf("validate account: %w", err)
	}
	if input.ClientSecret != "" {
		if input.Auth == models.AuthPassword {
			return models.Account{}, fmt.Errorf("%w: a password account has no client secret", cerrors.ErrWrongAuth)
		}
		if err := validateSecret("the client secret", input.ClientSecret, maxClientSecretBytes); err != nil {
			return models.Account{}, fmt.Errorf("validate client secret: %w", err)
		}
		if err := c.vault.Put(ctx, id, outbound.SecretClientSecret, input.ClientSecret); err != nil {
			return models.Account{}, fmt.Errorf("store client secret: %w", err)
		}
	}
	if err := c.store.Create(ctx, account); err != nil {
		_ = c.vault.DeleteAccount(ctx, id)
		return models.Account{}, fmt.Errorf("store account: %w", err)
	}
	return account, nil
}

func validateSecret(label string, value string, limit int) error {
	if strings.TrimSpace(value) == "" || len(value) > limit || strings.ContainsRune(value, 0) {
		return fmt.Errorf("%w: %s is empty, too long or malformed", cerrors.ErrInvalidAccount, label)
	}
	return nil
}
