//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is shown to the user.
package application

import (
	"context"
	"strings"

	"iworkflow/internal/modules/jira/domain/ports/outbound"
)

// AddTaskLink attaches a web link, for example the merge request of a task, to the Jira issue linked to the task.
type AddTaskLink struct {
	issues      outbound.IssueRepository
	connections outbound.ConnectionRepository
	client      outbound.JiraClient
}

// NewAddTaskLink builds the use case.
func NewAddTaskLink(issues outbound.IssueRepository, connections outbound.ConnectionRepository, client outbound.JiraClient) *AddTaskLink {
	return &AddTaskLink{issues: issues, connections: connections, client: client}
}

// Execute adds the link and reports whether it did. A task without a linked issue, or a blank URL, is left alone and
// reports false without error. Adding the same URL twice does not duplicate the link.
func (u *AddTaskLink) Execute(ctx context.Context, taskID string, url string, title string) (bool, error) {
	url = strings.TrimSpace(url)
	if url == "" {
		return false, nil
	}
	found, err := u.issues.FindByTaskID(ctx, taskID)
	if err != nil {
		return false, err
	}
	if found == nil {
		return false, nil
	}
	connection, err := requireConnection(ctx, u.connections)
	if err != nil {
		return false, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = url
	}
	if err := u.client.AddRemoteLink(ctx, connection, found.Key(), url, title); err != nil {
		return false, err
	}
	return true, nil
}
