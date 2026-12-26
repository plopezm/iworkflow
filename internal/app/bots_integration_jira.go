package app

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	botsmodels "iworkflow/internal/modules/bots/domain/models"
	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
	jiraapp "iworkflow/internal/modules/jira/application"
	jiramodels "iworkflow/internal/modules/jira/domain/models"
	jiradi "iworkflow/internal/modules/jira/infrastructure/di"
)

// The Jira actions the bots can run. The names are part of the approval scope, so they never change once released.
const (
	jiraBotID   = "jira"
	jiraBotName = "Jira"

	jiraBotActionSearch      = "search_issues"
	jiraBotActionRead        = "read_issue"
	jiraBotActionTransitions = "list_transitions"
	jiraBotActionComment     = "comment_issue"
	jiraBotActionCreate      = "create_issue"
	jiraBotActionTransition  = "transition_issue"
)

// jiraBotResourcePattern is the part of the gate's scope grammar a resource may use (see guard.ToolRequestTarget).
var jiraBotResourcePattern = regexp.MustCompile(`^[A-Za-z0-9._/@+-]{1,128}$`)

// jiraBotRefusal is a call refused before it ran, with its reason. The tool reports it to the user and the model as the reason, not
// as a failed action.
func jiraBotRefusal(reason string) error {
	return fmt.Errorf("%w: %s", berrors.ErrInvalidIntegrationArguments, reason)
}

// jiraBotIntegration is the Jira adapter of the bots' integrations tool. It maps each action onto a Jira use case and never
// lets the token leave it: the token is only read through Secrets, so the tool can scrub it.
type jiraBotIntegration struct {
	getConnection *jiraapp.GetConnection
	search        *jiraapp.SearchIssues
	read          *jiraapp.GetRemoteIssue
	transitions   *jiraapp.ListIssueTransitions
	comment       *jiraapp.AddIssueComment
	create        *jiraapp.CreateIssue
	transition    *jiraapp.TransitionRemoteIssue
	actions       []botsmodels.IntegrationAction
	// actionsErr is set when a static action definition is invalid. Configured reports it, so the tool does not list
	// a broken integration.
	actionsErr error
}

var _ botsoutbound.Integration = (*jiraBotIntegration)(nil)

// newJiraBotIntegration builds the Jira adapter over the jira module. It is registered in the composition root.
func newJiraBotIntegration(module *jiradi.Module) botsoutbound.Integration {
	actions, err := jiraBotActions()
	return &jiraBotIntegration{
		getConnection: module.GetConnection,
		search:        module.SearchIssues,
		read:          module.GetRemoteIssue,
		transitions:   module.ListTransitions,
		comment:       module.AddComment,
		create:        module.CreateIssue,
		transition:    module.TransitionRemoteIssue,
		actions:       actions,
		actionsErr:    err,
	}
}

// ID is the name the model uses for the integration.
func (j *jiraBotIntegration) ID() string { return jiraBotID }

// Name is the label the user reads.
func (j *jiraBotIntegration) Name() string { return jiraBotName }

// Configured reports whether a Jira connection is stored.
func (j *jiraBotIntegration) Configured(ctx context.Context) (bool, error) {
	if j.actionsErr != nil {
		return false, j.actionsErr
	}
	connection, err := j.getConnection.Execute(ctx)
	if err != nil {
		return false, fmt.Errorf("leer la conexión de Jira: %w", err)
	}
	return connection != nil, nil
}

// Actions lists the typed actions, reads and writes alike.
func (j *jiraBotIntegration) Actions() []botsmodels.IntegrationAction {
	return append([]botsmodels.IntegrationAction(nil), j.actions...)
}

// Secrets returns the stored token, so the tool removes it from every result and error.
func (j *jiraBotIntegration) Secrets(ctx context.Context) ([]string, error) {
	connection, err := j.getConnection.Execute(ctx)
	if err != nil {
		return nil, fmt.Errorf("leer la conexión de Jira: %w", err)
	}
	if connection == nil {
		return nil, nil
	}
	return []string{connection.Token()}, nil
}

// Resource names the issue or project a write touches: the issue key for a comment or a transition, the normalised project
// key for a new issue. The gate then grants an "always" answer for that target only. A read of an issue names it by its key too,
// which is the locator of the issue when it is kept as knowledge.
func (j *jiraBotIntegration) Resource(action string, args json.RawMessage) (string, error) {
	var resource string
	switch action {
	case jiraBotActionRead, jiraBotActionComment, jiraBotActionTransition:
		key, err := jiraBotIssueKey(args)
		if err != nil {
			return "", err
		}
		resource = key
	case jiraBotActionCreate:
		draft, err := jiraBotDraft(args)
		if err != nil {
			return "", err
		}
		resource = draft.ProjectKey()
	default:
		return "", fmt.Errorf("la acción %q de Jira no escribe en un recurso", action)
	}
	if !jiraBotResourcePattern.MatchString(resource) {
		return "", jiraBotRefusal("el destino de la escritura en Jira no es válido")
	}
	return resource, nil
}

// Summary is the headline of a write, shown to the user before approval.
func (j *jiraBotIntegration) Summary(action string, args json.RawMessage) (string, error) {
	switch action {
	case jiraBotActionComment:
		key, err := jiraBotIssueKey(args)
		if err != nil {
			return "", err
		}
		return "Comment on " + key, nil
	case jiraBotActionTransition:
		key, err := jiraBotIssueKey(args)
		if err != nil {
			return "", err
		}
		return "Transition " + key, nil
	case jiraBotActionCreate:
		draft, err := jiraBotDraft(args)
		if err != nil {
			return "", err
		}
		return "Create issue in " + draft.ProjectKey(), nil
	default:
		return "", fmt.Errorf("la acción %q de Jira no escribe en un recurso", action)
	}
}

// jiraBotActions defines the actions and their argument schemas. Every schema is an object, and a key it does not name is
// refused by the tool.
func jiraBotActions() ([]botsmodels.IntegrationAction, error) {
	definitions := []struct {
		name        string
		description string
		access      botsmodels.IntegrationAccess
		schema      string
	}{
		{
			name:        jiraBotActionSearch,
			description: "Searches Jira issues with a JQL query. Returns one window: at most max_results (50) issues from start_at. Reads only.",
			access:      botsmodels.AccessRead,
			schema:      `{"type":"object","properties":{"jql":{"type":"string"},"start_at":{"type":"integer"},"max_results":{"type":"integer"}},"required":["jql"],"additionalProperties":false}`,
		},
		{
			name:        jiraBotActionRead,
			description: "Reads one Jira issue live: summary, status, type, priority, people, labels and description. Reads only.",
			access:      botsmodels.AccessRead,
			schema:      `{"type":"object","properties":{"key":{"type":"string"}},"required":["key"],"additionalProperties":false}`,
		},
		{
			name:        jiraBotActionTransitions,
			description: "Lists the status changes Jira allows now for an issue, with their ids. Reads only.",
			access:      botsmodels.AccessRead,
			schema:      `{"type":"object","properties":{"key":{"type":"string"}},"required":["key"],"additionalProperties":false}`,
		},
		{
			name:        jiraBotActionComment,
			description: "Posts a comment on a Jira issue.",
			access:      botsmodels.AccessWrite,
			schema:      `{"type":"object","properties":{"key":{"type":"string"},"body":{"type":"string"}},"required":["key","body"],"additionalProperties":false}`,
		},
		{
			name:        jiraBotActionCreate,
			description: "Creates an issue in a Jira project with a summary, an issue type name and an optional description.",
			access:      botsmodels.AccessWrite,
			schema:      `{"type":"object","properties":{"project_key":{"type":"string"},"issue_type":{"type":"string"},"summary":{"type":"string"},"description":{"type":"string"}},"required":["project_key","issue_type","summary"],"additionalProperties":false}`,
		},
		{
			name:        jiraBotActionTransition,
			description: "Moves a Jira issue to another status with a transition id from list_transitions.",
			access:      botsmodels.AccessWrite,
			schema:      `{"type":"object","properties":{"key":{"type":"string"},"transition_id":{"type":"string"}},"required":["key","transition_id"],"additionalProperties":false}`,
		},
	}
	actions := make([]botsmodels.IntegrationAction, 0, len(definitions))
	for _, definition := range definitions {
		action, err := botsmodels.NewIntegrationAction(definition.name, definition.description, definition.access, json.RawMessage(definition.schema))
		if err != nil {
			return nil, fmt.Errorf("definición de la acción %q de Jira: %w", definition.name, err)
		}
		actions = append(actions, action)
	}
	return actions, nil
}

// jiraBotIssueKey reads the issue key of an action and checks it is a PROJ-123 key.
func jiraBotIssueKey(args json.RawMessage) (string, error) {
	var in struct {
		Key string `json:"key"`
	}
	if err := jiraBotDecode(args, &in); err != nil {
		return "", err
	}
	if !jiramodels.IsValidIssueKey(in.Key) {
		return "", jiraBotRefusal("la clave de la incidencia debe tener el formato PROJ-123")
	}
	return in.Key, nil
}

// jiraBotDraft reads and validates the arguments of a new issue.
func jiraBotDraft(args json.RawMessage) (jiramodels.IssueDraft, error) {
	var in struct {
		ProjectKey  string `json:"project_key"`
		IssueType   string `json:"issue_type"`
		Summary     string `json:"summary"`
		Description string `json:"description"`
	}
	if err := jiraBotDecode(args, &in); err != nil {
		return jiramodels.IssueDraft{}, err
	}
	draft, err := jiramodels.NewIssueDraft(in.ProjectKey, in.IssueType, in.Summary, in.Description)
	if err != nil {
		return jiramodels.IssueDraft{}, fmt.Errorf("%w: datos de la incidencia: %w", berrors.ErrInvalidIntegrationArguments, err)
	}
	return draft, nil
}

// jiraBotDecode reads the arguments of an action. The error names the problem, never the values.
func jiraBotDecode(args json.RawMessage, target any) error {
	if err := json.Unmarshal(args, target); err != nil {
		return fmt.Errorf("%w: argumentos de Jira no válidos: %w", berrors.ErrInvalidIntegrationArguments, err)
	}
	return nil
}
