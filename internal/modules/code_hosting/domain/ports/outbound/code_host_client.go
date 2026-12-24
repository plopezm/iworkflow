// Package outbound holds the interfaces the code_hosting use cases need from infrastructure.
package outbound

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
)

// CodeHostClient is the API of one provider (GitLab or GitHub). project is `namespace/project` on
// GitLab and `owner/repo` on GitHub.
type CodeHostClient interface {
	// CurrentUser returns the user the token authenticates; it also checks the connection.
	CurrentUser(ctx context.Context, settings models.CodeHostSettings) (string, error)
	BranchExists(ctx context.Context, settings models.CodeHostSettings, project string, branch string) (bool, error)
	// FindLatestMergeRequest returns the newest request of any state whose source is sourceBranch,
	// preferring an open one. It returns nil and no error when there is none.
	FindLatestMergeRequest(ctx context.Context, settings models.CodeHostSettings, project string, sourceBranch string) (*models.MergeRequest, error)
	CreateMergeRequest(ctx context.Context, settings models.CodeHostSettings, project string, request models.NewMergeRequest) (models.MergeRequest, error)
	GetMergeRequest(ctx context.Context, settings models.CodeHostSettings, project string, iid uint64) (models.MergeRequest, error)
	// LatestPipeline returns the latest pipeline with its jobs, or nil when there is none.
	LatestPipeline(ctx context.Context, settings models.CodeHostSettings, project string, iid uint64) (*models.Pipeline, error)
	// MergeMergeRequest merges the request; removeSourceBranch also deletes its source branch on the provider and squash merges its commits into one.
	MergeMergeRequest(ctx context.Context, settings models.CodeHostSettings, project string, iid uint64, removeSourceBranch bool, squash bool) (models.MergeRequest, error)

	// ListRepositories returns one page of the repositories the token can read.
	ListRepositories(ctx context.Context, settings models.CodeHostSettings, page models.Page) ([]models.Repository, error)
	GetRepository(ctx context.Context, settings models.CodeHostSettings, project string) (models.Repository, error)
	// ListIssues returns one page of the issues of the project in the given state. Pull requests are not issues.
	ListIssues(ctx context.Context, settings models.CodeHostSettings, project string, state models.ListState, page models.Page) ([]models.Issue, error)
	GetIssue(ctx context.Context, settings models.CodeHostSettings, project string, number uint64) (models.Issue, error)
	CreateIssue(ctx context.Context, settings models.CodeHostSettings, project string, issue models.NewIssue) (models.Issue, error)
	// ListMergeRequests returns one page of the pull or merge requests of the project in the given state.
	ListMergeRequests(ctx context.Context, settings models.CodeHostSettings, project string, state models.ListState, page models.Page) ([]models.MergeRequest, error)
	// CreateComment comments on an issue or on a pull or merge request (kind), never edits or deletes one.
	CreateComment(ctx context.Context, settings models.CodeHostSettings, project string, kind models.ThreadKind, number uint64, body string) (models.Comment, error)
}
