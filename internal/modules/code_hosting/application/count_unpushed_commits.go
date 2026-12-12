//nolint:wrapcheck // Port and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"time"

	"iworkflow/internal/modules/code_hosting/domain/ports/outbound"
)

// fetchTimeout bounds the refresh of the tracking ref: the panel must not wait on a slow provider.
const fetchTimeout = 8 * time.Second

// CountUnpushedCommits tells how many commits of the task branch origin does not have yet.
type CountUnpushedCommits struct {
	resolver *TaskProjectResolver
	remote   outbound.GitRemote
}

// NewCountUnpushedCommits builds the use case.
func NewCountUnpushedCommits(resolver *TaskProjectResolver, remote outbound.GitRemote) *CountUnpushedCommits {
	return &CountUnpushedCommits{resolver: resolver, remote: remote}
}

// ExecuteFor counts the unpushed commits of one repository of a multi-project task; an empty workspaceID is
// the primary one. known is false when origin has no copy of the branch yet.
func (u *CountUnpushedCommits) ExecuteFor(ctx context.Context, taskID string, workspaceID string) (int, bool, error) {
	resolved, err := u.resolver.ResolveFor(ctx, taskID, workspaceID)
	if err != nil {
		return 0, false, err
	}
	// Best effort: when the provider cannot be reached, or has no such branch yet, the count uses the last
	// state this clone recorded.
	fetchCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	_ = u.remote.FetchBranch(fetchCtx, resolved.Source.RepoPath, resolved.Source.Branch, resolved.Settings, resolved.Project) //nolint:errcheck // Best effort, see above.
	return u.remote.CommitsAhead(ctx, resolved.Source.RepoPath, resolved.Source.Branch)
}
