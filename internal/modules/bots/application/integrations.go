package application

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// maxIntegrationResultBytes caps what one action returns to the model, and the list of the integrations.
const maxIntegrationResultBytes int = 16 << 10

// integrationResource is what a write may name as its target: the characters a scope allows, bounded.
var integrationResource = regexp.MustCompile(`^[A-Za-z0-9._/@+-]{1,128}$`)

// Integrations runs the actions of the external integrations for the bots. A read runs at once. A write goes through the
// tool gate, which runs it only with the arguments the user approved: the scope, the summary and the executed arguments all come
// from the same bytes.
type Integrations struct {
	list []outbound.Integration
	byID map[string]outbound.Integration
	gate *ToolGate
}

// IntegrationListing is one configured integration and its actions, as the model reads them.
type IntegrationListing struct {
	ID      string
	Name    string
	Actions []models.IntegrationAction
}

// NewIntegrations registers the integrations on the gate that asks for the writes. Each id is a safe name and is registered
// once; each integration has at least one action, and its action names are unique. Any violation fails the registration.
func NewIntegrations(gate *ToolGate, integrations ...outbound.Integration) (*Integrations, error) {
	if gate == nil {
		return nil, fmt.Errorf("%w: the integrations need the tool gate", berrors.ErrInvalidIntegration)
	}
	byID := make(map[string]outbound.Integration, len(integrations))
	for _, integration := range integrations {
		if integration == nil {
			return nil, fmt.Errorf("%w: an integration is nil", berrors.ErrInvalidIntegration)
		}
		id := integration.ID()
		if !models.ValidIntegrationName(id) {
			return nil, fmt.Errorf("%w: integration id %q must be lower-case letters, digits and '_', starting with a letter", berrors.ErrInvalidIntegration, id)
		}
		if _, dup := byID[id]; dup {
			return nil, fmt.Errorf("%w: integration %q is registered twice", berrors.ErrInvalidIntegration, id)
		}
		actions := integration.Actions()
		if len(actions) == 0 {
			return nil, fmt.Errorf("%w: integration %q has no actions", berrors.ErrInvalidIntegration, id)
		}
		names := make(map[string]bool, len(actions))
		for _, action := range actions {
			if names[action.Name()] {
				return nil, fmt.Errorf("%w: integration %q has action %q twice", berrors.ErrInvalidIntegration, id, action.Name())
			}
			names[action.Name()] = true
		}
		byID[id] = integration
	}
	return &Integrations{list: append([]outbound.Integration(nil), integrations...), byID: byID, gate: gate}, nil
}

// Catalog lists the configured integrations, in registration order, with their actions. An integration whose configuration
// cannot be checked is left out and named in unchecked, so the model knows it exists.
func (u *Integrations) Catalog(ctx context.Context) (listed []IntegrationListing, unchecked []string) {
	for _, integration := range u.list {
		configured, err := integration.Configured(ctx)
		switch {
		case err != nil:
			unchecked = append(unchecked, integration.ID())
		case configured:
			listed = append(listed, IntegrationListing{ID: integration.ID(), Name: integration.Name(), Actions: integration.Actions()})
		}
	}
	return listed, unchecked
}

// Run executes an action for the bot and returns its result, bounded and without any credential. A read runs at once. A
// write asks the gate with the scope integration:<id>.<action>:<resource>, a summary of its arguments and the arguments
// themselves; it runs only when the gate allows that exact call. A refused or pending call does not run.
func (u *Integrations) Run(ctx context.Context, botID string, integrationID string, operation string, args json.RawMessage) (string, error) {
	integration, action, err := u.find(integrationID, operation)
	if err != nil {
		return "", err
	}
	args = normalizeArguments(args)
	if err := models.ValidateActionArguments(action.Schema(), args); err != nil {
		return "", fmt.Errorf("%s.%s: %w", integrationID, operation, err)
	}
	configured, err := integration.Configured(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: %s", berrors.ErrIntegrationUnavailable, integrationID)
	}
	if !configured {
		return "", fmt.Errorf("%w: %s", berrors.ErrIntegrationNotConfigured, integrationID)
	}
	secrets, err := integration.Secrets(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: %s", berrors.ErrIntegrationUnavailable, integrationID)
	}
	scrub := newRedactor(secrets)
	if action.Access() == models.AccessRead {
		output, err := integration.Execute(ctx, operation, args)
		return scrub.outcome(output, err)
	}
	resource, err := integration.Resource(operation, args)
	if err != nil {
		return "", scrub.failure(err)
	}
	if !integrationResource.MatchString(resource) {
		return "", fmt.Errorf("%w: %s.%s names no resource the scope can hold", berrors.ErrInvalidIntegrationArguments, integrationID, operation)
	}
	headline, err := integration.Summary(operation, args)
	if err != nil {
		return "", scrub.failure(err)
	}
	summary, err := buildSummary(headline, args, scrub.text)
	if err != nil {
		return "", fmt.Errorf("%s.%s: %w", integrationID, operation, err)
	}
	call := outbound.ToolCall{
		BotID:     botID,
		Scope:     "integration:" + integrationID + "." + operation + ":" + resource,
		Summary:   summary,
		Arguments: args,
	}
	return u.gate.Run(ctx, call, func(ctx context.Context) (string, error) {
		// The executed arguments are the approved ones: the same slice the gate has described and digested.
		output, err := integration.Execute(ctx, operation, call.Arguments)
		return scrub.outcome(output, err)
	})
}

// find returns the integration and the action named by the model.
func (u *Integrations) find(integrationID string, operation string) (outbound.Integration, models.IntegrationAction, error) {
	integration, ok := u.byID[integrationID]
	if !ok {
		return nil, models.IntegrationAction{}, fmt.Errorf("%w: %q", berrors.ErrUnknownIntegration, integrationID)
	}
	for _, action := range integration.Actions() {
		if action.Name() == operation {
			return integration, action, nil
		}
	}
	return nil, models.IntegrationAction{}, fmt.Errorf("%w: %s.%q", berrors.ErrUnknownIntegrationAction, integrationID, operation)
}

// normalizeArguments returns the arguments of a call. Empty arguments and null are an empty object. Every later step uses the
// returned bytes, so the approved and the executed arguments are the same.
func normalizeArguments(args json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(args)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return json.RawMessage("{}")
	}
	return append(json.RawMessage(nil), args...)
}

// BoundIntegrationText cuts text to the size an integration result may have, and says how much was left out.
func BoundIntegrationText(text string) string { return boundText(text, maxIntegrationResultBytes) }
