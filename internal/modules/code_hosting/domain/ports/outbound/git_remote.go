package outbound

import (
	"context"

	"iworkflow/internal/modules/code_hosting/domain/models"
)

// GitRemote reads and publishes branches through the `origin` remote of a repository.
type GitRemote interface {
	// OriginURL returns the URL of `origin`; it fails with errors.NoOrigin when there is none.
	OriginURL(ctx context.Context, repo string) (string, error)
	// PublishBranch pushes the local branch to the project of the provider, authenticating with the
	// token of settings and not with the system git credentials. The branch must exist in repo.
	PublishBranch(ctx context.Context, repo string, branch string, settings models.CodeHostSettings, project string) error
	// BranchHead returns the commit the local branch points to; it fails when the branch does not exist in repo.
	BranchHead(ctx context.Context, repo string, branch string) (string, error)
	// EnsureCommitsAhead makes sure branch has at least one commit ahead of base. When it has none, it
	// adds an empty commit without touching the working tree, because providers reject requests with
	// no commits. It reports whether it created that commit.
	EnsureCommitsAhead(ctx context.Context, repo string, branch string, base string) (bool, error)
	// FetchBranch refreshes the origin tracking ref of the branch from the project of the provider, with the
	// token of settings. It fails when the provider has no such branch or cannot be reached.
	FetchBranch(ctx context.Context, repo string, branch string, settings models.CodeHostSettings, project string) error
	// CommitsAhead counts the commits of the local branch that origin does not have yet. known is false
	// when origin has no copy of the branch (it was never pushed), and then the count is meaningless.
	CommitsAhead(ctx context.Context, repo string, branch string) (count int, known bool, err error)
}
