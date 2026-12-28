package outbound

import (
	"context"

	"iworkflow/internal/modules/cloud_accounts/domain/models"
)

// AccountStore keeps the non-secret configuration, the connection state and the bot assignment of the accounts. It
// never sees a secret.
type AccountStore interface {
	// Create stores a new account; it fails with errors.ErrAliasTaken when the alias is used.
	Create(ctx context.Context, account models.Account) error
	// Get returns one account, or errors.ErrAccountNotFound.
	Get(ctx context.Context, id string) (models.Account, error)
	// List returns every account ordered by alias.
	List(ctx context.Context) ([]models.Account, error)
	// Delete removes the account and its bot assignment; errors.ErrAccountNotFound when it does not exist.
	Delete(ctx context.Context, id string) error
	// SetConnection stores the connection state only; errors.ErrAccountNotFound when it does not exist.
	SetConnection(ctx context.Context, id string, connected bool, lastError string) error
	// SetLastError stores the safe last error only, leaving the connection state as it is; errors.ErrAccountNotFound when it
	// does not exist. A failed sign-in uses it, so it never writes back a connection state it read earlier.
	SetLastError(ctx context.Context, id string, lastError string) error
	// SetBots replaces the bots of the account; errors.ErrBotNotFound when a bot does not exist.
	SetBots(ctx context.Context, id string, botIDs []string) error
	// ListForBot returns the accounts assigned to one bot, ordered by alias.
	ListForBot(ctx context.Context, botID string) ([]models.Account, error)
}
