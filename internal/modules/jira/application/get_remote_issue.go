//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is shown to the user.
package application

import (
	"context"

	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/domain/ports/outbound"
)

// GetRemoteIssue reads one issue live from Jira. Unlike GetIssue it does not need the issue to be imported.
type GetRemoteIssue struct {
	connections outbound.ConnectionRepository
	client      outbound.JiraClient
}

// NewGetRemoteIssue builds the use case.
func NewGetRemoteIssue(connections outbound.ConnectionRepository, client outbound.JiraClient) *GetRemoteIssue {
	return &GetRemoteIssue{connections: connections, client: client}
}

// Execute returns the issue. A key that is not PROJ-123 is refused before anything is called.
func (u *GetRemoteIssue) Execute(ctx context.Context, key string) (models.RemoteIssue, error) {
	if !models.IsValidIssueKey(key) {
		return models.RemoteIssue{}, jiraerrors.InvalidIssueKey(key)
	}
	connection, err := requireConnection(ctx, u.connections)
	if err != nil {
		return models.RemoteIssue{}, err
	}
	return u.client.GetIssue(ctx, connection, key)
}
