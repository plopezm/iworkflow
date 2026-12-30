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

// ModelListingCache serves the listings already at hand, so a form can show them without asking the provider. It reports false
// when none is at hand; a listing of a changed or deleted provider is never at hand.
type ModelListingCache interface {
	Cached(provider models.Provider) ([]string, bool)
}
