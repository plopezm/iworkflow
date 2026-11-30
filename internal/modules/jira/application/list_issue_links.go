//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is shown to the user.
package application

import (
	"context"

	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/domain/ports/outbound"
)

// ListIssueLinks reads the web links of an issue (for example the merge requests of its tasks). They are read live from Jira.
type ListIssueLinks struct {
	connections outbound.ConnectionRepository
	client      outbound.JiraClient
}

// NewListIssueLinks builds the use case.
func NewListIssueLinks(connections outbound.ConnectionRepository, client outbound.JiraClient) *ListIssueLinks {
	return &ListIssueLinks{connections: connections, client: client}
}

// Execute returns the links of the issue.
func (u *ListIssueLinks) Execute(ctx context.Context, key string) ([]models.RemoteLink, error) {
	connection, err := requireConnection(ctx, u.connections)
	if err != nil {
		return nil, err
	}
	return u.client.RemoteLinks(ctx, connection, key)
}
