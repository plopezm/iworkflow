package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// botSources is the join of several sources of a bot's own integrations, such as its MCP servers and its cloud accounts.
// Each one answers for its own integrations, and the join keeps their order.
type botSources []outbound.BotIntegrations

var _ outbound.BotIntegrations = botSources(nil)

// NewBotSources joins the sources of a bot's own integrations. A nil source is skipped. A failing source does not hide the
// others: in a listing it is named as an integration that is not configured, with its cause, and a call naming an id that
// only the failed source could hold is answered with that cause. A cancelled context still fails the join.
func NewBotSources(sources ...outbound.BotIntegrations) outbound.BotIntegrations {
	joined := make(botSources, 0, len(sources))
	for _, source := range sources {
		if source != nil {
			joined = append(joined, source)
		}
	}
	return joined
}

// IntegrationsOf returns the integrations of every source, in source order, narrowed to only when it is set. A source that fails
// is listed as an unavailable integration when only is not set; when only is set, the failures are returned only if no source
// holds that id, so an id a healthy source has still resolves.
func (s botSources) IntegrationsOf(ctx context.Context, botID string, only string) ([]outbound.Integration, error) {
	var out []outbound.Integration
	var failures []error
	for index, source := range s {
		own, err := source.IntegrationsOf(ctx, botID, only)
		if err != nil {
			if cancelled(ctx, err) {
				return nil, fmt.Errorf("read the integrations of a source: %w", err)
			}
			failures = append(failures, err)
			if only == "" {
				out = append(out, unavailableSource{id: fmt.Sprintf("bot_source_%d", index+1), cause: err})
			}
			continue
		}
		out = append(out, own...)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read the integrations of a source: %w", err)
	}
	if only != "" && len(out) == 0 && len(failures) > 0 {
		// The cause is scrubbed of the usual forms of a credential: the sources' own secrets are not known here.
		return nil, fmt.Errorf("%w: %s", berrors.ErrIntegrationUnavailable, newRedactor(nil).cause(errors.Join(failures...)))
	}
	return out, nil
}

// cancelled reports whether a source failed because the call was cancelled or ran out of time.
func cancelled(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// unavailableSource stands for a source whose integrations could not be read. It is listed as not configured with its cause,
// as an MCP server whose tools cannot be read is, so the listing says what is missing and the other sources still work.
type unavailableSource struct {
	id    string
	cause error
}

var _ outbound.Integration = unavailableSource{}

// ID is the position of the failed source, since the source has no id of its own.
func (u unavailableSource) ID() string { return u.id }

// Name is the label the user reads.
func (u unavailableSource) Name() string { return "Bot integrations source" }

// Configured reports the failure: the source could not be read, so nothing of it is configured.
func (u unavailableSource) Configured(context.Context) (bool, error) { return false, u.cause }

// Actions is empty: the source has no integration to act on.
func (u unavailableSource) Actions() []models.IntegrationAction { return nil }

// Secrets is empty: the source holds no credential the tool can see.
func (u unavailableSource) Secrets(context.Context) ([]string, error) { return nil, nil }

// Resource refuses: the source cannot run anything.
func (u unavailableSource) Resource(string, json.RawMessage) (string, error) {
	return "", fmt.Errorf("%w: %w", berrors.ErrIntegrationUnavailable, u.cause)
}

// Summary refuses: the source cannot run anything.
func (u unavailableSource) Summary(string, json.RawMessage) (string, error) {
	return "", fmt.Errorf("%w: %w", berrors.ErrIntegrationUnavailable, u.cause)
}

// Execute refuses: the source cannot run anything.
func (u unavailableSource) Execute(context.Context, string, json.RawMessage) (string, error) {
	return "", fmt.Errorf("%w: %w", berrors.ErrIntegrationUnavailable, u.cause)
}
