package outbound

import (
	"context"
	"encoding/json"

	"iworkflow/internal/modules/bots/domain/models"
)

// Integration is an external service a bot acts on through the integrations tool, such as GitHub, GitLab or Jira. One
// adapter implements it in its own feature and is registered in the composition root (internal/app); the tool itself never
// changes when an integration is added.
//
// The adapter never returns or logs its credentials: Secrets lists them so the tool can remove them from every result,
// error and summary before the model or the user sees them.
type Integration interface {
	// ID is the stable name the model uses. It is a lower-case identifier (see models.ValidIntegrationName) and part of the
	// approval scope.
	ID() string
	// Name is the label the user reads.
	Name() string
	// Configured reports whether the integration has what it needs to run (for example a token). An integration that is not
	// configured is not listed, and a call to it does not run.
	Configured(ctx context.Context) (bool, error)
	// Actions lists the typed actions: name, description, read or write, and the schema of the arguments. The list does not
	// change while the adapter lives.
	Actions() []models.IntegrationAction
	// Secrets returns the credential values of the adapter. It may return none. The tool refuses to run a call when it cannot
	// tell which values are secret.
	Secrets(ctx context.Context) ([]string, error)
	// Resource names the object a write touches, derived from its arguments (for example "owner/repo"). It is part of the
	// approval scope, so it must be the same for the same arguments. It uses only letters, digits and ._/@+- and is not empty.
	// The tool calls it for write actions only.
	Resource(action string, args json.RawMessage) (string, error)
	// Summary is the headline of a write, for example "Create issue in owner/repo". The tool adds the arguments the user will
	// see to it. The tool calls it for write actions only.
	Summary(action string, args json.RawMessage) (string, error)
	// Execute runs the action with the arguments exactly as the model sent them, after the tool has checked them against the
	// schema of the action. A write runs only with the arguments the user approved.
	Execute(ctx context.Context, action string, args json.RawMessage) (string, error)
}

// BotIntegrations lists the integrations one bot adds on its own: its enabled MCP servers. A call reads the bot's servers and
// discovers their tools. A server whose tools cannot be read is returned as an integration that is not configured, with the
// cause, so the others still work. only, when set, limits the list to that integration id.
type BotIntegrations interface {
	IntegrationsOf(ctx context.Context, botID string, only string) ([]Integration, error)
}
