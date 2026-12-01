//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"errors"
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
// at the first failure: the rest is left for a retry, since Remove tolerates what is already gone.
func (l *TaskLifecycle) RemoveWorktrees(ctx context.Context, worktrees WorktreeRemover, task models.Task) error {
	repos, container, err := l.taskRepos(ctx, task, true)
	if err != nil {
		return err
	}
	for _, repo := range repos {
		if err := worktrees.Remove(ctx, repo.RepoPath, repo.WorktreePath, task.Branch); err != nil {
			return err
		}
	}
	if !container {
		return nil
	}
	return worktrees.RemoveContainer(ctx, task.WorktreePath)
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
