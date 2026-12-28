package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/persistence/gen"
)

// maxSecretBytes caps one stored secret, so a token set or a password never grows the database without limit.
const maxSecretBytes = 64 << 10

// SecretVault stores the secrets of the cloud accounts in SQLite, one row per account and kind. The values are plain
// text, like the other integration tokens of the app. A row cannot exist without its account: the foreign key refuses it,
// and deleting the account deletes its rows.
type SecretVault struct {
	queries *gen.Queries
}

var _ outbound.SecretVault = (*SecretVault)(nil)

// NewSecretVault builds the vault on an open, migrated database.
func NewSecretVault(db *sql.DB) *SecretVault {
	return &SecretVault{queries: gen.New(db)}
}

// Put stores or replaces one secret. An empty or oversized value is refused with errors.ErrInvalidAccount, and a secret
// for an account that does not exist with errors.ErrAccountNotFound; a refused write leaves the stored data unchanged.
func (v *SecretVault) Put(ctx context.Context, accountID string, kind outbound.SecretKind, value string) error {
	if value == "" {
		return fmt.Errorf("%w: the secret is empty", cerrors.ErrInvalidAccount)
	}
	if len(value) > maxSecretBytes {
		return fmt.Errorf("%w: the secret is larger than %d bytes", cerrors.ErrInvalidAccount, maxSecretBytes)
	}
	err := v.queries.UpsertSecret(ctx, gen.UpsertSecretParams{AccountID: accountID, Kind: string(kind), Value: value})
	if isSQLiteCode(err, sqliteConstraintForeignKey) {
		return cerrors.ErrAccountNotFound
	}
	if err != nil {
		return fmt.Errorf("%w: store secret: %w", cerrors.ErrSecretStoreUnavailable, err)
	}
	return nil
}

// Get returns one secret, or errors.ErrSecretNotFound when the account has no secret of that kind.
func (v *SecretVault) Get(ctx context.Context, accountID string, kind outbound.SecretKind) (string, error) {
	value, err := v.queries.GetSecret(ctx, gen.GetSecretParams{AccountID: accountID, Kind: string(kind)})
	if errors.Is(err, sql.ErrNoRows) {
		return "", cerrors.ErrSecretNotFound
	}
	if err != nil {
		return "", fmt.Errorf("%w: read secret: %w", cerrors.ErrSecretStoreUnavailable, err)
	}
	return value, nil
}

// DeleteAccount removes every secret of the account. An account with no secret is not an error.
func (v *SecretVault) DeleteAccount(ctx context.Context, accountID string) error {
	if err := v.queries.DeleteAccountSecrets(ctx, accountID); err != nil {
		return fmt.Errorf("%w: delete secrets: %w", cerrors.ErrSecretStoreUnavailable, err)
	}
	return nil
}
