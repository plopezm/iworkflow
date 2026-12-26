package di

import "iworkflow/internal/modules/bots/domain/ports/outbound"

// WithIntegrations registers the external integrations the bots can act on through the integrations tool. Each one is an
// adapter of its own feature; the composition root (internal/app) passes them here. A duplicate id fails NewModule.
func WithIntegrations(integrations ...outbound.Integration) ModuleOption {
	return func(s *moduleSettings) { s.integrations = append(s.integrations, integrations...) }
}
