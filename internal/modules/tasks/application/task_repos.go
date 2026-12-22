//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// TaskRepo is one git repository of a task: the workspace it belongs to, the repository itself, the folder of its
// worktree and the base branch it starts from. A single-project task has one; a multi-project task has one per project.
type TaskRepo struct {
	WorkspaceID  string
	RepoPath     string
	WorktreePath string
	BaseBranch   string
}

// Folder is the name of the folder that holds the worktree of the repository. It is the first segment of a path inside
// the container of a multi-project task.
func (r TaskRepo) Folder() string {
	return filepath.Base(r.WorktreePath)
}

// Workspaces returns every workspace: the repositories a master copy of a node result may sit in.
func (l *TaskLifecycle) Workspaces(ctx context.Context) ([]models.WorkspaceRef, error) {
	return l.workspaces.List(ctx)
}

// SetNodeResults sets the port that keeps the master copies of the node tasks. Without it no result is kept.
func (l *TaskLifecycle) SetNodeResults(results outbound.NodeResults) {
	l.results = results
}

// SetTaskProjects sets where the additional editable projects of the tasks are read from. Without it every task is
// single-project.
func (l *TaskLifecycle) SetTaskProjects(projects outbound.TaskProjectRepository) {
	l.taskProjects = projects
}

// TaskRepos returns the repositories of a task and whether its WorktreePath is a container holding one folder per
// repository. A task with no stored extra project is single-project: one repository, in its own worktree path, with
// the base branch of the task. Otherwise the repositories are the primary one (the task's workspace) and then the
// extra projects in the stored order; each lives in <container>/<WorkspaceDirName>, and an extra project with no base
// branch starts from the base branch of its workspace.
func (l *TaskLifecycle) TaskRepos(ctx context.Context, task models.Task) ([]TaskRepo, bool, error) {
	return l.taskRepos(ctx, task, false)
}

// taskRepos is TaskRepos. With skipMissing set, an extra project whose workspace no longer exists is left out (with a
// warning) instead of failing the lookup; the primary workspace is never left out. Only the removal uses it: the readers
// need every repository and keep failing on a missing one.
func (l *TaskLifecycle) taskRepos(ctx context.Context, task models.Task, skipMissing bool) ([]TaskRepo, bool, error) {
	primary, err := l.Workspace(ctx, task.WorkspaceID)
	if err != nil {
		return nil, false, err
	}
	extras, err := l.extraProjects(ctx, task.ID)
	if err != nil {
		return nil, false, err
	}
	if len(extras) == 0 {
		return []TaskRepo{{WorkspaceID: task.WorkspaceID, RepoPath: primary.Path, WorktreePath: task.WorktreePath, BaseBranch: task.BaseBranch}}, false, nil
	}
	repos := []TaskRepo{{WorkspaceID: task.WorkspaceID, RepoPath: primary.Path, WorktreePath: containerRepoPath(task.WorktreePath, primary), BaseBranch: task.BaseBranch}}
	for _, project := range extras {
		workspace, err := l.Workspace(ctx, project.WorkspaceID)
		if err != nil {
			if skipMissing && errors.Is(err, werrors.WorkspaceNotFound("")) {
				slog.Warn("skipping the repository of a workspace that no longer exists while removing the task", "task_id", task.ID.String(), "workspace_id", project.WorkspaceID)
				continue
			}
			return nil, false, err
		}
		baseBranch := project.BaseBranch
		if strings.TrimSpace(baseBranch) == "" {
			baseBranch = workspace.BaseBranch
		}
		repos = append(repos, TaskRepo{WorkspaceID: workspace.ID, RepoPath: workspace.Path, WorktreePath: containerRepoPath(task.WorktreePath, workspace), BaseBranch: baseBranch})
	}
	return repos, true, nil
}

// RemoveWorktrees removes the worktree and the branch of every repository of the task, then the container of a
// multi-project task. An extra project whose workspace no longer exists is skipped, so it cannot block the rest. It stops
// at the first failure: the rest is left for a retry, since Remove tolerates what is already gone. A remote task's
// worktrees live on its node, so they are removed there (see removeNodeWorktrees), never on this PC. Once the worktrees
// are gone, the master copies of a node task's result are released: the task is merged or discarded, and nothing else
// needs them.
func (l *TaskLifecycle) RemoveWorktrees(ctx context.Context, worktrees WorktreeRemover, task models.Task) error {
	repos, container, err := l.taskRepos(ctx, task, true)
	if err != nil {
		return err
	}
	if task.NodeID != "" {
		if err := l.removeNodeWorktrees(ctx, worktrees, task, repos); err != nil {
			return err
		}
	} else {
		for _, repo := range repos {
			if err := worktrees.Remove(ctx, repo.RepoPath, repo.WorktreePath, task.Branch); err != nil {
				return err
			}
		}
	}
	if err := l.releaseResults(ctx, task, repos); err != nil {
		return err
	}
	if !container {
		return nil
	}
	return worktrees.RemoveContainer(ctx, task.WorktreePath)
}

// removeNodeWorktrees removes the worktrees of a remote task on its node. A task whose result this PC holds had its node
// worktrees removed by the sync, so the node is not asked again. Otherwise the node worktree is removed now, best effort:
// the node may be offline, and a discard or a reset must not fail because of it. A worktree that is not gone is named in the
// log, so it can be removed by hand. A task that never got a worktree has none to remove.
func (l *TaskLifecycle) removeNodeWorktrees(ctx context.Context, worktrees WorktreeRemover, task models.Task, repos []TaskRepo) error {
	if task.WorktreePath == "" {
		return nil
	}
	synced, err := l.NodeResultSynced(ctx, task)
	if err != nil {
		return err
	}
	if synced {
		return nil
	}
	nodeCtx := outbound.WithWorktreeNode(ctx, task.NodeID)
	for _, repo := range repos {
		if err := worktrees.Remove(nodeCtx, repo.RepoPath, repo.WorktreePath, task.Branch); err != nil {
			slog.Warn("could not remove the worktree of a task on its node; it stays there until the node removes it", "task_id", task.ID.String(), "node_id", task.NodeID, "path", repo.WorktreePath, "error", err)
		}
	}
	return nil
}

// NodeResultSynced reports whether this PC holds the result of every repository of a node task: the master copy that the
// review and the merge read. A local task has no node result, so it is never synced here. Without a result port nothing
// is held.
func (l *TaskLifecycle) NodeResultSynced(ctx context.Context, task models.Task) (bool, error) {
	if task.NodeID == "" || l.results == nil {
		return false, nil
	}
	ref, err := outbound.NodeResultRef(task.NodeID, task.ID.String())
	if err != nil {
		return false, err
	}
	repos, _, err := l.TaskRepos(ctx, task)
	if err != nil {
		return false, err
	}
	for _, repo := range repos {
		held, err := l.results.HasResult(ctx, repo.RepoPath, ref)
		if err != nil {
			return false, err
		}
		if !held {
			return false, nil
		}
	}
	return true, nil
}

// RequireResultSynced is the check before a node task is merged: every repository of the task must hold its result on
// this PC. A result the master does not hold yet (the sync is pending, or the node is unreachable) is not ready, and the
// merge changes nothing. A local task has no result to check.
func (l *TaskLifecycle) RequireResultSynced(ctx context.Context, task models.Task) error {
	if task.NodeID == "" {
		return nil
	}
	synced, err := l.NodeResultSynced(ctx, task)
	if err != nil {
		return err
	}
	if !synced {
		return fmt.Errorf("%w: el resultado de la tarea todavía no está sincronizado en este PC", werrors.ErrNodeNotReady)
	}
	return nil
}

// releaseResults deletes the master copy of the result of a node task in each of its repositories. It runs once the task is
// merged or discarded. A local task has no result, and a composition without a result port holds none to release. Each
// repository is released on its own: a repository whose release fails does not stop the others, and the failures are
// returned together. A copy that is already gone is not an error, so a retry releases only what is left.
func (l *TaskLifecycle) releaseResults(ctx context.Context, task models.Task, repos []TaskRepo) error {
	if task.NodeID == "" || l.results == nil {
		return nil
	}
	ref, err := outbound.NodeResultRef(task.NodeID, task.ID.String())
	if err != nil {
		return err
	}
	var failures []error
	for _, repo := range repos {
		if err := l.results.ReleaseResult(ctx, repo.RepoPath, ref); err != nil {
			failures = append(failures, fmt.Errorf("liberar la copia de %s: %w", repo.RepoPath, err))
		}
	}
	return errors.Join(failures...)
}

// ReleaseNodeResults deletes the master copies of the result of a node task, in each of its repositories, before the node
// worktree is made live again (a resume or a new session). The copy describes the head the node had at its last sync, and
// the agent is about to change that head, so until the task finishes and syncs again it is not synced: the merge and the
// diff of its result are refused. A local task has nothing to release.
func (l *TaskLifecycle) ReleaseNodeResults(ctx context.Context, task models.Task) error {
	if task.NodeID == "" || l.results == nil {
		return nil
	}
	repos, _, err := l.TaskRepos(ctx, task)
	if err != nil {
		return err
	}
	return l.releaseResults(ctx, task, repos)
}

// extraProjects returns the stored additional projects of a task. Without a store there are none.
func (l *TaskLifecycle) extraProjects(ctx context.Context, taskID models.TaskID) ([]models.TaskProject, error) {
	if l.taskProjects == nil {
		return nil, nil
	}
	return l.taskProjects.ListByTask(ctx, taskID)
}

// markProjectMerged records that an extra project of the task was integrated, with the range it had (nil when not
// captured). Only a multi-project task has extra projects to mark.
func (l *TaskLifecycle) markProjectMerged(ctx context.Context, taskID models.TaskID, workspaceID string, rng *models.DiffRange) error {
	if l.taskProjects == nil {
		return werrors.InvalidTaskProject(workspaceID)
	}
	return l.taskProjects.MarkMerged(ctx, taskID, workspaceID, rng)
}

// recordProjectRange stores the range of an extra project of the task before its merge, so a retry knows the range is
// already pinned. The project stays unmerged.
func (l *TaskLifecycle) recordProjectRange(ctx context.Context, taskID models.TaskID, workspaceID string, rng models.DiffRange) error {
	if l.taskProjects == nil {
		return werrors.InvalidTaskProject(workspaceID)
	}
	return l.taskProjects.RecordRange(ctx, taskID, workspaceID, rng)
}

// clearProjectRange drops the range of an extra project of the task after its merge conflicted, so a retry pins it again.
// The project keeps its merged flag.
func (l *TaskLifecycle) clearProjectRange(ctx context.Context, taskID models.TaskID, workspaceID string) error {
	if l.taskProjects == nil {
		return werrors.InvalidTaskProject(workspaceID)
	}
	return l.taskProjects.ClearRange(ctx, taskID, workspaceID)
}

// containerRepoPath is the folder of the worktree of a workspace inside the container of a multi-project task.
func containerRepoPath(container string, workspace models.WorkspaceRef) string {
	return filepath.Join(container, models.WorkspaceDirName(workspace.Name, workspace.ID))
}

// editableProjects describes the repositories of a multi-project task for the launch prompt. Every repository has
// the task branch; its folder is named after the workspace.
func editableProjects(repos []TaskRepo, branch string) []models.EditableProject {
	projects := make([]models.EditableProject, 0, len(repos))
	for _, repo := range repos {
		projects = append(projects, models.EditableProject{
			Label:      repo.Folder(),
			Path:       repo.WorktreePath,
			Branch:     branch,
			BaseBranch: repo.BaseBranch,
		})
	}
	return projects
}
