package application

import (
	"context"
	"errors"
	"fmt"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// AccountSecrets lists the secret values of an account, so the bot integration can remove them from every result, error
// and summary before the model or the user sees them. It returns the values only to the caller that redacts them and
// never stores or logs them.
type AccountSecrets struct {
	vault  outbound.SecretVault
	tokens *TokenBook
}

// NewAccountSecrets builds the use case.
func NewAccountSecrets(vault outbound.SecretVault, tokens *TokenBook) *AccountSecrets {
	return &AccountSecrets{vault: vault, tokens: tokens}
}

// Execute returns the client secret, the password and the access and refresh tokens that exist, without empty values.
// A missing entry is not an error; a secret store that cannot answer is, so the caller never runs without knowing what to
// hide.
func (s *AccountSecrets) Execute(ctx context.Context, accountID string) ([]string, error) {
	values := make([]string, 0, 4)
	for _, kind := range []outbound.SecretKind{outbound.SecretClientSecret, outbound.SecretPassword} {
		value, err := s.vault.Get(ctx, accountID, kind)
		switch {
		case errors.Is(err, cerrors.ErrSecretNotFound):
			continue
		case err != nil:
			return nil, fmt.Errorf("read %s: %w", kind, err)
		case value != "":
			values = append(values, value)
		}
	}
	tokens, err := s.tokens.Load(ctx, accountID)
	switch {
	case errors.Is(err, cerrors.ErrNotConnected):
		return values, nil
	case err != nil:
		return nil, fmt.Errorf("read tokens: %w", err)
	}
	for _, token := range []string{tokens.AccessToken, tokens.RefreshToken} {
		if token != "" {
			values = append(values, token)
		}
	}
	return values, nil
}
