//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/errors"
	"iworkflow/internal/modules/code_hosting/domain/models"
	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// configuredSettings returns the saved connection of the provider. A provider with nothing saved is NotConfigured, so the
// provider is never called without a URL and a token.
func configuredSettings(ctx context.Context, repository outbound.CodeHostSettingsRepository, provider models.HostingProvider) (models.CodeHostSettings, error) {
	settings, err := repository.Get(ctx, provider)
	if err != nil {
		return models.CodeHostSettings{}, err
	}
	if settings == nil {
		return models.CodeHostSettings{}, errors.NotConfigured(provider)
	}
	return *settings, nil
}
