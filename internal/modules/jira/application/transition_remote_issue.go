//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is shown to the user.
package application

import (
	"context"
	"strings"
	"unicode"

	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/domain/ports/outbound"
)

// maxTransitionIDDigits bounds a Jira transition id, which is a short number.
const maxTransitionIDDigits int = 20

// TransitionRemoteIssue moves an issue to another status in Jira, without touching the local copy. The bot uses it for
// issues that are not imported; the user's board keeps using TransitionIssue.
type TransitionRemoteIssue struct {
	connections outbound.ConnectionRepository
	client      outbound.JiraClient
}

// NewTransitionRemoteIssue builds the use case.
func NewTransitionRemoteIssue(connections outbound.ConnectionRepository, client outbound.JiraClient) *TransitionRemoteIssue {
	return &TransitionRemoteIssue{connections: connections, client: client}
}

// Execute applies the transition. The key must be PROJ-123 and the transition id a short number; anything else is refused
// before Jira is called. Jira refuses a transition the workflow does not allow from the current status.
func (u *TransitionRemoteIssue) Execute(ctx context.Context, key string, transitionID string) error {
	if !models.IsValidIssueKey(key) {
		return jiraerrors.InvalidIssueKey(key)
	}
	id := strings.TrimSpace(transitionID)
	if id == "" || len(id) > maxTransitionIDDigits || strings.IndexFunc(id, notDigit) >= 0 {
		return jiraerrors.InvalidInput("el identificador de la transición debe ser un número")
	}
	connection, err := requireConnection(ctx, u.connections)
	if err != nil {
		return err
	}
	return u.client.Transition(ctx, connection, key, id)
}

func notDigit(r rune) bool { return !unicode.IsDigit(r) || r > unicode.MaxASCII }
