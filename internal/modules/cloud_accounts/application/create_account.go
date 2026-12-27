package application

import (
	"context"
	"errors"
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

// Execute validates the input, stores the account and then its client secret. A secret row needs its account row, so the
// account goes first; a failed secret write removes the account again, and nothing is left behind.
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
	}
	if err := c.store.Create(ctx, account); err != nil {
		return models.Account{}, fmt.Errorf("store account: %w", err)
	}
	if input.ClientSecret == "" {
		return account, nil
	}
	if err := c.vault.Put(ctx, id, outbound.SecretClientSecret, input.ClientSecret); err != nil {
		err = fmt.Errorf("store client secret: %w", err)
		if cleanup := c.store.Delete(context.WithoutCancel(ctx), id); cleanup != nil {
			err = errors.Join(err, fmt.Errorf("remove the account again: %w", cleanup))
		}
		return models.Account{}, err
	}
	return account, nil
}

func validateSecret(label string, value string, limit int) error {
	if strings.TrimSpace(value) == "" || len(value) > limit || strings.ContainsRune(value, 0) {
		return fmt.Errorf("%w: %s is empty, too long or malformed", cerrors.ErrInvalidAccount, label)
	}
	return nil
}
