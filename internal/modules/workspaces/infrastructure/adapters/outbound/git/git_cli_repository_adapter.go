// Package git inspects and initializes repositories through the git CLI.
//
//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"iworkflow/internal/core/gitx"
	werrors "iworkflow/internal/modules/workspaces/domain/errors"
	"iworkflow/internal/modules/workspaces/domain/models"
	"iworkflow/internal/modules/workspaces/domain/ports/outbound"
)

// notARepositoryMessage is the git message for a folder outside any repository (English, see LC_ALL=C).
const notARepositoryMessage = "not a git repository"

// initialCommitIdentity is used only when the repository has no git identity configured.
var initialCommitIdentity = []string{"-c", "user.name=iworkflow", "-c", "user.email=iworkflow@localhost"}

// RepositoryAdapter implements outbound.GitRepository with the git CLI.
type RepositoryAdapter struct{}

var _ outbound.GitRepository = (*RepositoryAdapter)(nil)

// NewRepositoryAdapter builds the adapter.
func NewRepositoryAdapter() *RepositoryAdapter {
	return &RepositoryAdapter{}
}

// Inspect resolves the repository root, whether HEAD has commits and the current branch. A missing
// folder is PathNotFound; a folder outside any repository is NotAGitRepository.
func (a *RepositoryAdapter) Inspect(ctx context.Context, path string) (models.GitRepositoryInfo, error) {
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return models.GitRepositoryInfo{}, werrors.PathNotFound(path)
	}
	// LC_ALL=C keeps git's message in English, so the match below does not depend on the locale.
	toplevel, err := gitx.RunRawEnv(ctx, path, []string{"LC_ALL=C"}, "rev-parse", "--show-toplevel")
	if err != nil {
		return models.GitRepositoryInfo{}, werrors.Git(err.Error())
	}
	if !toplevel.Success {
		// Only the "not a repository" failure means the folder is not one. Any other failure (corrupt
		// repository, unreadable config, ownership checks) is reported as-is so nothing re-initializes it.
		if strings.Contains(strings.ToLower(toplevel.Stderr), notARepositoryMessage) {
			return models.GitRepositoryInfo{}, werrors.NotAGitRepository(path)
		}
		return models.GitRepositoryInfo{}, werrors.Git(toplevel.Stderr)
	}
	root := strings.TrimSpace(toplevel.Stdout)
	requested, err := filepath.EvalSymlinks(path)
	if err != nil {
		return models.GitRepositoryInfo{}, werrors.PathNotFound(path)
	}

	hasCommits, err := runSucceeds(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil {
		return models.GitRepositoryInfo{}, err
	}
	branch, err := gitx.RunRaw(ctx, root, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return models.GitRepositoryInfo{}, werrors.Git(err.Error())
	}
	currentBranch := ""
	if branch.Success {
		currentBranch = strings.TrimSpace(branch.Stdout)
	}
	return models.GitRepositoryInfo{Root: root, Requested: filepath.Clean(requested), CurrentBranch: currentBranch, HasCommits: hasCommits}, nil
}

// fetchTimeout bounds the refresh of the remotes, so an unreachable remote cannot hold the form for long.
const fetchTimeout = 30 * time.Second

// BranchExists reports whether a local branch or a remote-tracking one ("origin/develop") exists.
func (a *RepositoryAdapter) BranchExists(ctx context.Context, root string, branch string) (bool, error) {
	local, err := runSucceeds(ctx, root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil || local {
		return local, err
	}
	return runSucceeds(ctx, root, "rev-parse", "--verify", "--quiet", "refs/remotes/"+branch)
}

// ListBranches lists the local branches, then the remote-tracking ones, each group sorted by name. The symbolic
// remote HEAD ("origin/HEAD") is skipped.
func (a *RepositoryAdapter) ListBranches(ctx context.Context, root string) ([]string, error) {
	local, err := gitx.Run(ctx, root, "for-each-ref", "--format=%(refname:short)", "--sort=refname", "refs/heads")
	if err != nil {
		return nil, werrors.Git(err.Error())
	}
	remote, err := gitx.Run(ctx, root, "for-each-ref", "--format=%(refname)", "--sort=refname", "refs/remotes")
	if err != nil {
		return nil, werrors.Git(err.Error())
	}
	branches := nonEmptyLines(local)
	for _, ref := range nonEmptyLines(remote) {
		name := strings.TrimPrefix(ref, "refs/remotes/")
		if strings.HasSuffix(name, "/HEAD") {
			continue
		}
		branches = append(branches, name)
	}
	return branches, nil
}

// RefreshRemotes fetches and prunes every remote.
func (a *RepositoryAdapter) RefreshRemotes(ctx context.Context, root string) error {
	fetchCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	if _, err := gitx.Run(fetchCtx, root, "fetch", "--quiet", "--all", "--prune"); err != nil {
		return werrors.Git(err.Error())
	}
	return nil
}

// nonEmptyLines splits git output into its trimmed, non-empty lines.
func nonEmptyLines(output string) []string {
	var lines []string
	for _, line := range strings.Split(output, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// InitRepository creates the folder (and missing parents) and runs `git init` on the branch.
func (a *RepositoryAdapter) InitRepository(ctx context.Context, path string, initialBranch string) error {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return werrors.IO(err.Error())
	}
	if _, err := gitx.Run(ctx, path, "init", "-q", "-b", initialBranch); err != nil {
		return werrors.Git(err.Error())
	}
	return nil
}

// CreateInitialCommit creates an empty commit that points HEAD at it, without touching the index.
// The commit gets a fallback identity when the repository has none configured.
func (a *RepositoryAdapter) CreateInitialCommit(ctx context.Context, root string) error {
	emptyTree, err := gitx.RunWithStdin(ctx, root, nil, "hash-object", "-t", "tree", "-w", "--stdin")
	if err != nil {
		return werrors.Git(err.Error())
	}

	identityArgs, err := identityArguments(ctx, root)
	if err != nil {
		return err
	}
	commitArgs := append(identityArgs, "commit-tree", emptyTree, "-m", "Initial commit")
	commitSha, err := gitx.Run(ctx, root, commitArgs...)
	if err != nil {
		return werrors.Git(err.Error())
	}
	if _, err := gitx.Run(ctx, root, "update-ref", "HEAD", commitSha); err != nil {
		return werrors.Git(err.Error())
	}
	return nil
}

// identityArguments returns the `-c` overrides needed to commit, empty when an identity is configured.
func identityArguments(ctx context.Context, dir string) ([]string, error) {
	name, err := gitx.RunRaw(ctx, dir, "config", "user.name")
	if err != nil {
		return nil, werrors.Git(err.Error())
	}
	email, err := gitx.RunRaw(ctx, dir, "config", "user.email")
	if err != nil {
		return nil, werrors.Git(err.Error())
	}
	hasIdentity := name.Success && strings.TrimSpace(name.Stdout) != "" &&
		email.Success && strings.TrimSpace(email.Stdout) != ""
	if hasIdentity {
		return nil, nil
	}
	return append([]string(nil), initialCommitIdentity...), nil
}

// runSucceeds runs git and reports whether it exited with status 0. Only a failure to start git is an error.
func runSucceeds(ctx context.Context, dir string, args ...string) (bool, error) {
	output, err := gitx.RunRaw(ctx, dir, args...)
	if err != nil {
		return false, werrors.Git(err.Error())
	}
	return output.Success, nil
}

// RootCommits lists the parentless commits reachable from HEAD. An unborn HEAD has none. It fails with the
// errors of Inspect when the folder is missing or is not in a repository.
func (a *RepositoryAdapter) RootCommits(ctx context.Context, path string) ([]string, error) {
	info, err := a.Inspect(ctx, path)
	if err != nil {
		return nil, err
	}
	if !info.HasCommits {
		return nil, nil
	}
	output, err := gitx.Run(ctx, info.Root, "rev-list", "--max-parents=0", "HEAD")
	if err != nil {
		return nil, werrors.Git(err.Error())
	}
	return strings.Fields(output), nil
}

// HasLinkedWorktrees reports whether the repository has worktrees besides the main one. The main worktree is
// always the first one listed by `git worktree list`.
func (a *RepositoryAdapter) HasLinkedWorktrees(ctx context.Context, root string) (bool, error) {
	output, err := gitx.Run(ctx, root, "worktree", "list", "--porcelain")
	if err != nil {
		return false, werrors.Git(err.Error())
	}
	count := 0
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "worktree ") {
			count++
		}
	}
	return count > 1, nil
}

// RepairWorktrees runs `git worktree repair` from the repository, which reconnects the linked worktrees that
// were left behind when the repository folder moved.
func (a *RepositoryAdapter) RepairWorktrees(ctx context.Context, root string) error {
	if _, err := gitx.Run(ctx, root, "worktree", "repair"); err != nil {
		return werrors.Git(err.Error())
	}
	return nil
}
