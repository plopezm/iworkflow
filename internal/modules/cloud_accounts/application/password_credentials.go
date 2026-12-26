package application

import (
	"context"
	"errors"
	"fmt"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// Credentials is the user name and password of a password-mode Exchange account, for the EWS adapter's NTLM or Basic
// transport. It is never logged: its formatting prints no secret.
type Credentials struct {
	UserName string
	Password string
}

// String hides the password.
func (c Credentials) String() string {
	return "Credentials{UserName: " + c.UserName + ", Password: [redacted]}"
}

// GoString hides the password.
func (c Credentials) GoString() string { return c.String() }

// PasswordCredentials gives the wiring layer the credentials of a password account.
type PasswordCredentials struct {
	store outbound.AccountStore
	vault outbound.SecretVault
}

// NewPasswordCredentials builds the use case.
func NewPasswordCredentials(store outbound.AccountStore, vault outbound.SecretVault) *PasswordCredentials {
	return &PasswordCredentials{store: store, vault: vault}
}

// Execute returns the credentials of an Exchange password account. It fails with errors.ErrWrongAuth for any other
// account and with errors.ErrNotConnected when no password is stored.
func (p *PasswordCredentials) Execute(ctx context.Context, accountID string) (Credentials, error) {
	account, err := p.store.Get(ctx, accountID)
	if err != nil {
		return Credentials{}, fmt.Errorf("read account: %w", err)
	}
	if account.Kind() != models.KindExchange || account.Auth() != models.AuthPassword {
		return Credentials{}, cerrors.ErrWrongAuth
	}
	password, err := p.vault.Get(ctx, accountID, outbound.SecretPassword)
	if errors.Is(err, cerrors.ErrSecretNotFound) {
		return Credentials{}, cerrors.ErrNotConnected
	}
	if err != nil {
		return Credentials{}, fmt.Errorf("read password: %w", err)
	}
	return Credentials{UserName: account.Settings().UserName, Password: password}, nil
}
