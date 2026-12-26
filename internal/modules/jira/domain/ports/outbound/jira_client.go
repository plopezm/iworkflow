// Package outbound declares the ports the jira use cases depend on. Adapters implement them.
package outbound

import (
	"context"

	"iworkflow/internal/modules/jira/domain/models"
)

// JiraClient talks to the Jira Server/Data Center REST API v2. Every method takes the connection, so
// the client holds no credentials of its own.
type JiraClient interface {
	// Verify checks URL and token and returns the display name of the authenticated user.
	Verify(ctx context.Context, connection models.Connection) (string, error)
	// Search returns the issues of one JQL query, bounded by the adapter's import limit.
	Search(ctx context.Context, connection models.Connection, jql string) (models.SearchResult, error)
	// SearchPage returns one window of a JQL search: startAt and maxResults bound what is read, and the answer says how many
	// issues match. Unlike Search it does not follow the pages by itself.
	SearchPage(ctx context.Context, connection models.Connection, jql string, startAt int, maxResults int) (models.SearchPage, error)
	// CreateIssue creates the issue and returns the key Jira gave it.
	CreateIssue(ctx context.Context, connection models.Connection, draft models.IssueDraft) (string, error)
	GetIssue(ctx context.Context, connection models.Connection, key string) (models.RemoteIssue, error)
	Comments(ctx context.Context, connection models.Connection, key string) ([]models.Comment, error)
	AddComment(ctx context.Context, connection models.Connection, key string, body string) error
	// RemoteLinks returns the web links attached to the issue.
	RemoteLinks(ctx context.Context, connection models.Connection, key string) ([]models.RemoteLink, error)
	// AddRemoteLink attaches a web link (for example a merge request) to the issue. The URL identifies the link, so adding
	// the same URL again updates it instead of duplicating it.
	AddRemoteLink(ctx context.Context, connection models.Connection, key string, url string, title string) error
	// AddWorklog logs time on the issue and returns the id Jira gave the worklog.
	AddWorklog(ctx context.Context, connection models.Connection, key string, worklog models.Worklog) (string, error)
	Transitions(ctx context.Context, connection models.Connection, key string) ([]models.Transition, error)
	Transition(ctx context.Context, connection models.Connection, key string, transitionID string) error
}
