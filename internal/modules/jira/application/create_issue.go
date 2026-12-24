//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is shown to the user.
package application

import (
	"context"

	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/domain/ports/outbound"
)

// CreateIssue creates an issue in Jira. The draft is validated when it is built, so the use case only sends it.
type CreateIssue struct {
	connections outbound.ConnectionRepository
	client      outbound.JiraClient
}

// NewCreateIssue builds the use case.
func NewCreateIssue(connections outbound.ConnectionRepository, client outbound.JiraClient) *CreateIssue {
	return &CreateIssue{connections: connections, client: client}
}

// Execute creates the issue and returns its key.
func (u *CreateIssue) Execute(ctx context.Context, draft models.IssueDraft) (string, error) {
	connection, err := requireConnection(ctx, u.connections)
	if err != nil {
		return "", err
	}
	return u.client.CreateIssue(ctx, connection, draft)
}
