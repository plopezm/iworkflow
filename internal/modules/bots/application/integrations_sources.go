package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// botSources is the join of several sources of a bot's own integrations, such as its MCP servers and its cloud accounts.
// Each one answers for its own integrations, and the join keeps their order.
type botSources []outbound.BotIntegrations

var _ outbound.BotIntegrations = botSources(nil)

// NewBotSources joins the sources of a bot's own integrations. A nil source is skipped. A failing source fails the listing,
// so a bot never sees a partial list it cannot tell from a complete one; the failure of one source's integration is the
// source's own business (see outbound.BotIntegrations).
func NewBotSources(sources ...outbound.BotIntegrations) outbound.BotIntegrations {
	joined := make(botSources, 0, len(sources))
	for _, source := range sources {
		if source != nil {
			joined = append(joined, source)
		}
	}
	return joined
}

// IntegrationsOf returns the integrations of every source, in source order, narrowed to only when it is set.
func (s botSources) IntegrationsOf(ctx context.Context, botID string, only string) ([]outbound.Integration, error) {
	var out []outbound.Integration
	for _, source := range s {
		own, err := source.IntegrationsOf(ctx, botID, only)
		if err != nil {
			return nil, fmt.Errorf("read the integrations of a source: %w", err)
		}
		out = append(out, own...)
	}
	return out, nil
}
