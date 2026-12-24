//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is shown to the user.
package application

import (
	"context"
	"strings"

	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
	"iworkflow/internal/modules/jira/domain/models"
	"iworkflow/internal/modules/jira/domain/ports/outbound"
)

// Bounds of one search window asked by the bot's tools.
const (
	// DefaultSearchPageSize is the window size when the caller names none.
	DefaultSearchPageSize int = 20
	// MaxSearchPageSize caps the window size, so one answer cannot flood a tool result.
	MaxSearchPageSize int = 50
)

// SearchIssues reads one window of a JQL search live from Jira. It does not import anything.
type SearchIssues struct {
	connections outbound.ConnectionRepository
	client      outbound.JiraClient
}

// NewSearchIssues builds the use case.
func NewSearchIssues(connections outbound.ConnectionRepository, client outbound.JiraClient) *SearchIssues {
	return &SearchIssues{connections: connections, client: client}
}

// Execute returns the window that starts at startAt and holds at most maxResults issues. A non-positive size takes the
// default, a size above the cap is cut to the cap, and a negative start is the first issue.
func (u *SearchIssues) Execute(ctx context.Context, jql string, startAt int, maxResults int) (models.SearchPage, error) {
	trimmed := strings.TrimSpace(jql)
	if trimmed == "" {
		return models.SearchPage{}, jiraerrors.InvalidInput("la búsqueda JQL no puede estar vacía")
	}
	connection, err := requireConnection(ctx, u.connections)
	if err != nil {
		return models.SearchPage{}, err
	}
	if startAt < 0 {
		startAt = 0
	}
	switch {
	case maxResults <= 0:
		maxResults = DefaultSearchPageSize
	case maxResults > MaxSearchPageSize:
		maxResults = MaxSearchPageSize
	}
	return u.client.SearchPage(ctx, connection, trimmed, startAt, maxResults)
}
