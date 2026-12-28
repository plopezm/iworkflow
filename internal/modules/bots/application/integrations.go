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
// tool gate, which runs it only with the arguments the user approved: the scope, the summary, the detail and the executed
// arguments all come from the same bytes.
type Integrations struct {
	list []outbound.Integration
	gate *ToolGate
	// bots adds the integrations of each bot on its own, its MCP servers. Nil when the bots have none.
	bots outbound.BotIntegrations
}

// IntegrationListing is one configured integration and its actions, as the model reads them.
type IntegrationListing struct {
	ID      string
	Name    string
	Actions []models.IntegrationAction
}

// UncheckedIntegration is an integration whose configuration could not be checked. It is left out of the list; its cause says why,
// scrubbed of the credentials and in one line.
type UncheckedIntegration struct {
	ID    string
	Cause string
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
	return &Integrations{list: append([]outbound.Integration(nil), integrations...), gate: gate}, nil
}

// Catalog lists the configured integrations, in registration order, with their actions. When only is an integration id, the list
// holds that integration alone; an id that is not registered is an error. An integration whose configuration cannot be checked is
// left out and named in unchecked, with its cause.
func (u *Integrations) Catalog(ctx context.Context, botID string, only string) ([]IntegrationListing, []UncheckedIntegration, error) {
	all, err := u.integrationsOf(ctx, botID, only)
	if err != nil {
		return nil, nil, err
	}
	var listed []IntegrationListing
	var unchecked []UncheckedIntegration
	for _, integration := range all {
		if _, ok := integration.(*mcpIntegration); ok {
			// The tools of an MCP server come from outside, listed or not: the call marks the conversation for them only.
			NoteExternalRead(ctx)
		}
		configured, err := integration.Configured(ctx)
		switch {
		case err != nil:
			unchecked = append(unchecked, UncheckedIntegration{ID: integration.ID(), Cause: redactorOf(ctx, integration).cause(err)})
		case configured:
			listed = append(listed, IntegrationListing{ID: integration.ID(), Name: integration.Name(), Actions: integration.Actions()})
		}
	}
	return listed, unchecked, nil
}

// redactorOf is the redactor of an integration's credentials. When they cannot be read, only the usual forms of a credential are
// removed, since the values themselves are not known.
func redactorOf(ctx context.Context, integration outbound.Integration) redactor {
	secrets, err := integration.Secrets(ctx)
	if err != nil {
		return newRedactor(nil)
	}
	return newRedactor(secrets)
}

// Run executes an action for the bot and returns its result, bounded and without any credential. A read runs at once. A write asks
// the gate with the scope integration:<id>.<action>:<resource>, a summary of its arguments, their full detail and the arguments
// themselves; it runs only when the gate allows that exact call. A refused or pending call does not run.
func (u *Integrations) Run(ctx context.Context, botID string, integrationID string, operation string, args json.RawMessage) (string, error) {
	integration, action, err := u.find(ctx, botID, integrationID, operation)
	if err != nil {
		return "", err
	}
	args = normalizeArguments(args)
	// The configuration is checked first: an integration that is not configured reads as such, whatever its credentials would say.
	configured, err := integration.Configured(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %s", berrors.ErrIntegrationUnavailable, integrationID, redactorOf(ctx, integration).cause(err))
	}
	if !configured {
		return "", fmt.Errorf("%w: %s", berrors.ErrIntegrationNotConfigured, integrationID)
	}
	// The credentials are read next, so every error of the call, the schema's included, is scrubbed of them: an argument name that
	// is a credential is never echoed back.
	secrets, err := integration.Secrets(ctx)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %s", berrors.ErrIntegrationUnavailable, integrationID, newRedactor(nil).cause(err))
	}
	scrub := newRedactor(secrets)
	if err := models.ValidateActionArguments(action.Schema(), args); err != nil {
		return "", scrub.failure(fmt.Errorf("%s.%s: %w", integrationID, operation, err))
	}
	if action.Access() == models.AccessRead {
		output, err := integration.Execute(ctx, operation, args)
		return scrub.outcome(output, err)
	}
	// A write whose arguments carry a declared credential is refused before anything is asked: the user approves exactly the text
	// that is sent, and that text never holds a credential.
	if scrub.carriedBy(args) {
		return "", fmt.Errorf("%w: %s.%s: the arguments carry a credential of the integration; nothing is asked and nothing runs",
			berrors.ErrInvalidIntegrationArguments, integrationID, operation)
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
	summary, err := buildSummary(headline, args, scrub.declared)
	if err != nil {
		return "", fmt.Errorf("%s.%s: %w", integrationID, operation, err)
	}
	detail, err := buildDetail(args)
	if err != nil {
		return "", fmt.Errorf("%s.%s: %w", integrationID, operation, err)
	}
	call := outbound.ToolCall{
		BotID:     botID,
		Scope:     "integration:" + integrationID + "." + operation + ":" + resource,
		Summary:   summary,
		Detail:    detail,
		Arguments: args,
	}
	return u.gate.Run(ctx, call, func(ctx context.Context) (string, error) {
		// The executed arguments are the approved ones: the same slice the gate has described and digested.
		output, err := integration.Execute(ctx, operation, call.Arguments)
		return scrub.outcome(output, err)
	})
}

// IntegrationSource is the text of an issue or a request read through an integration, with the source it is kept under.
type IntegrationSource struct {
	Kind    models.KnowledgeKind
	Locator string
	Text    string
}

// ReadSource runs the read of an issue or a pull request and names the source it is kept under: the integration and the resource
// the read is of. Only the reads integrationSourceKind lists are accepted, and only those of the kind asked for; any other
// operation, any write and a kind mismatch are refused before anything runs. The text is the result of Run, so it holds no
// credential and is cut like any result.
func (u *Integrations) ReadSource(ctx context.Context, botID string, integrationID string, operation string, args json.RawMessage, want models.KnowledgeKind) (IntegrationSource, error) {
	kind, ok := integrationSourceKind(operation)
	if !ok {
		return IntegrationSource{}, fmt.Errorf("%w: %s.%s is not a read of an issue or a pull request", berrors.ErrInvalidKnowledge, integrationID, operation)
	}
	if kind != want {
		return IntegrationSource{}, fmt.Errorf("%w: %s.%s reads a %s, not a %s", berrors.ErrInvalidKnowledge, integrationID, operation, kind, want)
	}
	integration, action, err := u.find(ctx, botID, integrationID, operation)
	if err != nil {
		return IntegrationSource{}, err
	}
	if action.Access() != models.AccessRead {
		return IntegrationSource{}, fmt.Errorf("%w: %s.%s is a write", berrors.ErrInvalidKnowledge, integrationID, operation)
	}
	args = normalizeArguments(args)
	resource, err := integration.Resource(operation, args)
	if err != nil {
		return IntegrationSource{}, fmt.Errorf("%s.%s: %s", integrationID, operation, redactorOf(ctx, integration).cause(err))
	}
	locator, err := models.KnowledgeLocator(kind, integrationID+":"+resource)
	if err != nil {
		return IntegrationSource{}, fmt.Errorf("%s.%s: %w", integrationID, operation, err)
	}
	text, err := u.Run(ctx, botID, integrationID, operation, args)
	if err != nil {
		return IntegrationSource{}, err
	}
	return IntegrationSource{Kind: kind, Locator: locator, Text: text}, nil
}

// integrationSourceKind returns the kind of the source a read action fetches. Only the read actions of the integrations for an
// issue or a request count; every other action is not a source.
func integrationSourceKind(operation string) (models.KnowledgeKind, bool) {
	switch operation {
	case "get_issue", "read_issue":
		return models.KnowledgeIssue, true
	case "get_pull_request", "get_merge_request":
		return models.KnowledgePR, true
	}
	return "", false
}

// WithBotIntegrations adds the source of the integrations each bot has on its own (its MCP servers). It is set once, when the
// module is composed; the registered integrations are unchanged.
func (u *Integrations) WithBotIntegrations(bots outbound.BotIntegrations) *Integrations {
	u.bots = bots
	return u
}

// integrationsOf returns the integrations a call of the bot sees: the registered ones, then the bot's own. only, when set, narrows
// the list to that id; an id the bot does not have is ErrUnknownIntegration. A failing source of the bot's own integrations does
// not hide the registered ones: when only names one of them, it still resolves. The failure is returned when the listing is
// cancelled, when the whole listing is that failure, or when only names an id nothing else holds.
func (u *Integrations) integrationsOf(ctx context.Context, botID string, only string) ([]outbound.Integration, error) {
	var out []outbound.Integration
	for _, integration := range u.list {
		if only == "" || integration.ID() == only {
			out = append(out, integration)
		}
	}
	var ownErr error
	if u.bots != nil {
		own, err := u.bots.IntegrationsOf(ctx, botID, only)
		if err != nil {
			ownErr = fmt.Errorf("read the bot's integrations: %w", err)
		}
		out = append(out, own...)
	}
	if ownErr != nil && (ctx.Err() != nil || only == "" || len(out) == 0) {
		return nil, ownErr
	}
	if only != "" && len(out) == 0 {
		return nil, fmt.Errorf("%w: %q", berrors.ErrUnknownIntegration, only)
	}
	return out, nil
}

// find returns the integration and the action named by the model, among the integrations the bot sees.
func (u *Integrations) find(ctx context.Context, botID string, integrationID string, operation string) (outbound.Integration, models.IntegrationAction, error) {
	integrations, err := u.integrationsOf(ctx, botID, integrationID)
	if err != nil {
		return nil, models.IntegrationAction{}, err
	}
	var integration outbound.Integration
	for _, candidate := range integrations {
		if candidate.ID() == integrationID {
			integration = candidate
			break
		}
	}
	if integration == nil {
		return nil, models.IntegrationAction{}, fmt.Errorf("%w: %q", berrors.ErrUnknownIntegration, integrationID)
	}
	for _, action := range integration.Actions() {
		if action.Name() == operation {
			return integration, action, nil
		}
	}
	// An integration whose configuration cannot be read has no actions: the cause is the answer, not an unknown action.
	if _, err := integration.Configured(ctx); err != nil {
		return nil, models.IntegrationAction{}, fmt.Errorf("%w: %s: %s", berrors.ErrIntegrationUnavailable, integrationID, redactorOf(ctx, integration).cause(err))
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

// BoundListText cuts the list of the integrations to the size a result may have, and says what was left out and how to see it.
func BoundListText(text string) string { return cutBytes(text, maxIntegrationResultBytes, listNote) }
