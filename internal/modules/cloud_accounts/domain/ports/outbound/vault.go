package outbound

import "context"

// SecretKind names one secret of an account. Each account has at most one entry per kind.
type SecretKind string

const (
	// SecretClientSecret is the OAuth application secret, when the provider needs one.
	SecretClientSecret SecretKind = "client_secret"
	// SecretToken is the OAuth token set, encoded by the application.
	SecretToken SecretKind = "token"
	// SecretPassword is the password of a password account.
	SecretPassword SecretKind = "password"
)

// SecretVault holds every secret of every account, in the database. Values never leave the vault except through Get, and
// an implementation returns errors.ErrSecretStoreUnavailable when the store fails, never a value in the error.
type SecretVault interface {
	// Put stores or replaces one secret; the value must not be empty.
	Put(ctx context.Context, accountID string, kind SecretKind, value string) error
	// Get returns one secret, or errors.ErrSecretNotFound.
	Get(ctx context.Context, accountID string, kind SecretKind) (string, error)
	// DeleteAccount removes every secret of the account. Missing entries are not an error.
	DeleteAccount(ctx context.Context, accountID string) error
}
