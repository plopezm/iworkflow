// Package outbound holds the interfaces the bots use cases need from infrastructure.
package outbound

import (
	"context"

	"iworkflow/internal/modules/bots/domain/models"
)

// BotRepository persists bots.
type BotRepository interface {
	// ListBots returns the bots ordered by name.
	ListBots(ctx context.Context) ([]models.Bot, error)
	// GetBot fails with ErrBotNotFound.
	GetBot(ctx context.Context, id string) (models.Bot, error)
	// SaveBot inserts a new bot. It fails with ErrProviderNotFound when a referenced provider does not exist.
	SaveBot(ctx context.Context, bot models.Bot) error
	// UpdateBot replaces every editable field. It fails with ErrBotNotFound or ErrProviderNotFound.
	UpdateBot(ctx context.Context, bot models.Bot) error
	// RecordDirectory stores real as the real path of the bot's directory, when the bot still has the directory workdir and
	// has no record or the same one. It reports false when it stored nothing.
	RecordDirectory(ctx context.Context, id string, workdir string, real string) (bool, error)
	// DeleteBot removes the bot. It fails with ErrBotNotFound.
	DeleteBot(ctx context.Context, id string) error
}

// ProviderRepository persists model providers.
type ProviderRepository interface {
	// ListProviders returns the providers ordered by name.
	ListProviders(ctx context.Context) ([]models.Provider, error)
	// GetProvider fails with ErrProviderNotFound.
	GetProvider(ctx context.Context, id string) (models.Provider, error)
	// SaveProvider inserts a new provider.
	SaveProvider(ctx context.Context, provider models.Provider) error
	// UpdateProvider replaces every editable field. It fails with ErrProviderNotFound.
	UpdateProvider(ctx context.Context, provider models.Provider) error
	// DeleteProvider removes the provider. It fails with ErrProviderNotFound or ErrProviderInUse.
	DeleteProvider(ctx context.Context, id string) error
}

// IDGenerator creates identifiers, so tests can fix them.
type IDGenerator interface {
	NewID() string
}
