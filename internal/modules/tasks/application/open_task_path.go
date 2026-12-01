//nolint:wrapcheck // Domain errors are returned unwrapped: the handler maps them to their user-visible text.
package application

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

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
	Exists(ctx context.Context, path string) bool
}

// NewOpenTaskPath builds the use case. home is the home folder that a leading ~ stands for.
func NewOpenTaskPath(lifecycle *TaskLifecycle, opener outbound.PathOpener, home string) *OpenTaskPath {
	return &OpenTaskPath{lifecycle: lifecycle, opener: opener, home: home}
}

// SetPathExistence sets how the use case checks, for a container task, which repository folder holds a relative path.
// Without it a relative path always resolves against the worktree of the task.
func (u *OpenTaskPath) SetPathExistence(existence PathExistence) {
	u.existence = existence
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
	path, err = u.resolveInRepos(ctx, task, raw, path)
	if err != nil {
		return err
	}
	if err := u.opener.Open(ctx, path); err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	return nil
}

// resolveInRepos returns the path to open for a link. For a container task a relative link keeps the container-relative
// path when it exists; otherwise it takes the first repository folder of the task (in TaskRepos order) that holds it.
// When none holds it, or the task is single-project, it returns containerPath unchanged.
func (u *OpenTaskPath) resolveInRepos(ctx context.Context, task models.Task, raw string, containerPath string) (string, error) {
	if u.existence == nil || !task.Status.HasWorktree() || !isRelativeOpenPath(raw) || u.existence.Exists(ctx, containerPath) {
		return containerPath, nil
	}
	repos, container, err := u.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return "", err
	}
	if !container {
		return containerPath, nil
	}
	for _, repo := range repos {
		candidate, err := models.ResolveOpenPath(raw, repo.WorktreePath, u.home)
		if err != nil {
			return "", err
		}
		if u.existence.Exists(ctx, candidate) {
			return candidate, nil
		}
	}
	return containerPath, nil
}

// isRelativeOpenPath reports whether a link is resolved against a worktree: it is neither absolute nor a ~ path.
func isRelativeOpenPath(raw string) bool {
	path := strings.TrimSpace(raw)
	if path == "" || path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		return false
	}
	return !filepath.IsAbs(path)
}
