package di

import "iworkflow/internal/modules/bots/domain/ports/outbound"

// WithIntegrationSources adds sources of a bot's own integrations, such as the cloud accounts assigned to it. They join the
// MCP servers of each bot; the composition root passes each feature's source here, never imports it.
func WithIntegrationSources(sources ...outbound.BotIntegrations) ModuleOption {
	return func(s *moduleSettings) { s.sources = append(s.sources, sources...) }
}

// WithIntegrations registers the external integrations the bots can act on through the integrations tool. Each one is an
// adapter of its own feature; the composition root (internal/app) passes them here. A duplicate id fails NewModule.
func WithIntegrations(integrations ...outbound.Integration) ModuleOption {
	return func(s *moduleSettings) { s.integrations = append(s.integrations, integrations...) }
}
