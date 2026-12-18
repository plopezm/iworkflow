//nolint:wrapcheck // Domain errors are returned unwrapped: the handler maps them to their user-visible text.
package application

import (
	"context"
	"fmt"
	"log/slog"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// OpenTaskPath opens, with the system, a file or folder that the agent mentioned in the chat. A relative path is
// resolved against the worktree of the task, so the link of an agent that talks about "src/main.go" lands on its file.
type OpenTaskPath struct {
	lifecycle *TaskLifecycle
	opener    outbound.PathOpener
	home      string
	existence PathExistence
}

// PathExistence reports whether a path exists on the disk. It only looks: it never opens the path.
// outbound.Worktree satisfies it.
type PathExistence interface {
	Exists(ctx context.Context, path string) (bool, error)
}

// NewOpenTaskPath builds the use case. home is the home folder that a leading ~ stands for. existence tells, for a
// container task, which repository folder holds a relative link. A nil existence means no repository lookup: every
// relative link resolves against the worktree of the task.
func NewOpenTaskPath(lifecycle *TaskLifecycle, opener outbound.PathOpener, home string, existence PathExistence) *OpenTaskPath {
	return &OpenTaskPath{lifecycle: lifecycle, opener: opener, home: home, existence: existence}
}

// Execute resolves and opens the path.
func (u *OpenTaskPath) Execute(ctx context.Context, id models.TaskID, raw string) error {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return err
	}
	worktree := ""
	if task.Status.HasWorktree() {
		worktree = task.WorktreePath
	}
	path, err := models.ResolveOpenPath(raw, worktree, u.home)
	if err != nil {
		return err
	}
	path = u.resolveInRepos(ctx, task, raw, path)
	if err := u.opener.Open(ctx, path); err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	return nil
}

// resolveInRepos returns the path to open for a link. For a container task a relative link keeps the container-relative
// path when it exists; otherwise it takes the first repository folder of the task (in TaskRepos order) that holds it.
// When none holds it, or the task is single-project, it returns containerPath unchanged. The lookup only refines a link:
// when the repositories cannot be read, the link stays in the task worktree and the failure is logged, so opening a
// link never fails because of it.
func (u *OpenTaskPath) resolveInRepos(ctx context.Context, task models.Task, raw string, containerPath string) string {
	if !u.needsRepoLookup(ctx, task, raw, containerPath) {
		return containerPath
	}
	repos, container, err := u.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		slog.Warn("could not read the repositories of the task to resolve a link; the link stays in the task worktree", "task_id", task.ID.String(), "error", err)
		return containerPath
	}
	if !container {
		return containerPath
	}
	return u.firstRepoHolding(ctx, repos, raw, containerPath)
}

// needsRepoLookup reports whether a link must be looked up in the repositories of the task. It must be when a path check is
// configured, the task has a worktree, the link is relative, and the container does not hold the path itself.
func (u *OpenTaskPath) needsRepoLookup(ctx context.Context, task models.Task, raw string, containerPath string) bool {
	switch {
	case u.existence == nil:
		return false
	case !task.Status.HasWorktree():
		return false
	case !models.IsRelativeOpenPath(raw):
		return false
	case u.pathExists(ctx, containerPath):
		return false
	default:
		return true
	}
}

// pathExists reports whether the path exists. A host that cannot tell leaves the link where it was: the path is taken as
// missing, so the open falls back to the worktree of the task instead of failing.
func (u *OpenTaskPath) pathExists(ctx context.Context, path string) bool {
	exists, err := u.existence.Exists(ctx, path)
	if err != nil {
		slog.Warn("could not check whether a link of a task exists", "path", path, "error", err)
		return false
	}
	return exists
}

// firstRepoHolding returns the link resolved in the first repository that holds it, or containerPath when none does. A
// repository the link cannot be resolved in is skipped, because it cannot hold the link.
func (u *OpenTaskPath) firstRepoHolding(ctx context.Context, repos []TaskRepo, raw string, containerPath string) string {
	for _, repo := range repos {
		candidate, err := models.ResolveOpenPath(raw, repo.WorktreePath, u.home)
		if err != nil {
			slog.Warn("skipping a repository of the task that cannot resolve a link", "workspace_id", repo.WorkspaceID, "error", err)
			continue
		}
		if u.pathExists(ctx, candidate) {
			return candidate
		}
	}
	return containerPath
}
