package outbound

import (
	"context"

	"iworkflow/internal/modules/bots/domain/models"
)

// ModelCatalog lists the models a provider offers, by id, in the order the provider gives them. The listing is what the bot
// form offers; the stored model of a bot is not checked against it.
type ModelCatalog interface {
	// Models fails with ErrProviderRequest or ErrProviderResponse when the provider cannot list its models.
	Models(ctx context.Context, provider models.Provider) ([]string, error)
}
