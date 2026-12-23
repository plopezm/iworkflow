//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// GetTaskDiff returns the changes of a task against its base. While the worktree exists the live diff is
// read, so uncommitted changes show up. A merged task is regenerated from the commit range recorded when
// it was integrated.
type GetTaskDiff struct {
	lifecycle *TaskLifecycle
	worktrees outbound.Worktree
}

// NewGetTaskDiff builds the use case.
func NewGetTaskDiff(lifecycle *TaskLifecycle, worktrees outbound.Worktree) *GetTaskDiff {
	return &GetTaskDiff{lifecycle: lifecycle, worktrees: worktrees}
}

// Execute returns the diff of the primary repository of the task.
func (u *GetTaskDiff) Execute(ctx context.Context, id models.TaskID) (models.TaskDiff, error) {
	return u.ExecuteFor(ctx, id, "")
}

// ExecuteFor returns the diff of the repository that the project names: its workspace ID, or the empty project for
// the primary repository. A project the task does not have is an error. A merged task keeps the range recorded for
// its primary repository, whatever the project.
func (u *GetTaskDiff) ExecuteFor(ctx context.Context, id models.TaskID, project string) (models.TaskDiff, error) {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return models.TaskDiff{}, err
	}
	// A node task's worktree calls run on its node. Once the node released the worktree, the diff is the master's: the
	// synced result of the task, diffed on this PC.
	nodeCtx := outbound.WithWorktreeNode(ctx, task.NodeID)
	if task.Status == models.StatusMerged && task.DiffRange != nil {
		repoPath, rng, err := mergedRepoRange(ctx, u.lifecycle, task, project)
		if err != nil {
			return models.TaskDiff{}, err
		}
		if rng != nil {
			return u.worktrees.DiffRange(ctx, repoPath, *rng)
		}
	}
	if task.Status.IsClosed() {
		return models.TaskDiff{}, invalidState("ver diff", task.Status)
	}
	repo, err := resolveTaskRepo(ctx, u.lifecycle, task, project)
	if err != nil {
		return models.TaskDiff{}, err
	}
	// A finished node task whose result the master holds is read from that copy, so its node is not asked. Otherwise, with the
	// agent working, the changes are not committed yet: the worktree itself is read.
	synced, err := nodeResultReady(ctx, u.lifecycle, task)
	if err != nil {
		return models.TaskDiff{}, err
	}
	if !synced {
		exists, err := u.worktrees.Exists(nodeCtx, repo.WorktreePath)
		if err != nil {
			return models.TaskDiff{}, err
		}
		if exists {
			return u.worktrees.DiffLive(nodeCtx, repo.WorktreePath, repo.BaseBranch)
		}
	}
	branch, err := taskBranchRef(task)
	if err != nil {
		return models.TaskDiff{}, err
	}
	// The master copy is read with no node in the context: the node is not resolved for it (see requireMasterCopy).
	if err := requireMasterCopy(ctx, u.lifecycle, task); err != nil {
		return models.TaskDiff{}, err
	}
	return u.worktrees.Diff(ctx, repo.RepoPath, repo.BaseBranch, branch)
}

// Repos returns the repositories whose diffs the panel shows: the primary one first, then the extra projects of the
// task in their stored order. A single-project task has one.
func (u *GetTaskDiff) Repos(ctx context.Context, id models.TaskID) ([]TaskRepo, error) {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	repos, _, err := u.lifecycle.TaskRepos(ctx, task)
	return repos, err
}

// GetTaskCommittedDiff returns the commits of a task against its base, without the uncommitted changes of its
// worktree. A merged task is regenerated from the commit range recorded when it was integrated.
type GetTaskCommittedDiff struct {
	lifecycle *TaskLifecycle
	worktrees outbound.Worktree
}

// NewGetTaskCommittedDiff builds the use case.
func NewGetTaskCommittedDiff(lifecycle *TaskLifecycle, worktrees outbound.Worktree) *GetTaskCommittedDiff {
	return &GetTaskCommittedDiff{lifecycle: lifecycle, worktrees: worktrees}
}

// Execute returns the committed diff of the primary repository of the task.
func (u *GetTaskCommittedDiff) Execute(ctx context.Context, id models.TaskID) (models.TaskDiff, error) {
	return u.ExecuteFor(ctx, id, "")
}

// ExecuteFor returns the committed diff of the repository that the project names, with the same rules as
// GetTaskDiff.ExecuteFor.
func (u *GetTaskCommittedDiff) ExecuteFor(ctx context.Context, id models.TaskID, project string) (models.TaskDiff, error) {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return models.TaskDiff{}, err
	}
	// The node task's calls run on its node, and its synced result is diffed on this PC (see GetTaskDiff.ExecuteFor).
	nodeCtx := outbound.WithWorktreeNode(ctx, task.NodeID)
	if task.Status == models.StatusMerged && task.DiffRange != nil {
		repoPath, rng, err := mergedRepoRange(ctx, u.lifecycle, task, project)
		if err != nil {
			return models.TaskDiff{}, err
		}
		if rng != nil {
			return u.worktrees.DiffRange(ctx, repoPath, *rng)
		}
	}
	if task.Status.IsClosed() {
		return models.TaskDiff{}, invalidState("ver diff", task.Status)
	}
	repo, err := resolveTaskRepo(ctx, u.lifecycle, task, project)
	if err != nil {
		return models.TaskDiff{}, err
	}
	synced, err := nodeResultReady(ctx, u.lifecycle, task)
	if err != nil {
		return models.TaskDiff{}, err
	}
	if !synced {
		exists, err := u.worktrees.Exists(nodeCtx, repo.WorktreePath)
		if err != nil {
			return models.TaskDiff{}, err
		}
		if exists {
			return u.worktrees.DiffCommitted(nodeCtx, repo.WorktreePath, repo.BaseBranch)
		}
	}
	branch, err := taskBranchRef(task)
	if err != nil {
		return models.TaskDiff{}, err
	}
	// The master copy is read with no node in the context: the node is not resolved for it (see requireMasterCopy).
	if err := requireMasterCopy(ctx, u.lifecycle, task); err != nil {
		return models.TaskDiff{}, err
	}
	return u.worktrees.Diff(ctx, repo.RepoPath, repo.BaseBranch, branch)
}

// taskBranchRef returns the branch the master-side git calls compare for a task. On this PC that is the task's own branch.
// A node task's branch lives on its node: the master compares the ref of its synced result, which the sync stores in each
// repository of the task (outbound.NodeResultRef), and the calls for it carry the node (outbound.WithWorktreeNode).
func taskBranchRef(task models.Task) (string, error) {
	if task.NodeID == "" {
		return task.Branch, nil
	}
	return outbound.NodeResultRef(task.NodeID, task.ID.String())
}

// requireMasterCopy is the check before the master copy of a node task's result is read or merged: the result must be on
// this PC. The call that reads it carries no node, so the node is never resolved for it, and a node that is disabled or
// removed does not block a review or a merge of a result the master holds. A local task has no result to check.
func requireMasterCopy(ctx context.Context, lifecycle *TaskLifecycle, task models.Task) error {
	if task.NodeID == "" {
		return nil
	}
	return lifecycle.RequireResultSynced(ctx, task)
}

// nodeResultReady reports whether a node task is finished (awaiting review or in conflict) and its result is on this PC.
// Only then is the master copy the answer of its diff: a task that runs again is read from its node worktree.
func nodeResultReady(ctx context.Context, lifecycle *TaskLifecycle, task models.Task) (bool, error) {
	if !task.Status.CanMerge() {
		return false, nil
	}
	return lifecycle.NodeResultSynced(ctx, task)
}

// TaskRepoFor returns the repository of the project among the repositories of a task: the empty project is the
// primary repository (the first one), any other project is the workspace ID of a repository of the task. A project
// the task does not have is an error.
func TaskRepoFor(repos []TaskRepo, project string) (TaskRepo, error) {
	if len(repos) == 0 {
		return TaskRepo{}, werrors.InvalidTaskProject(project)
	}
	if project == "" {
		return repos[0], nil
	}
	for _, repo := range repos {
		if repo.WorkspaceID == project {
			return repo, nil
		}
	}
	return TaskRepo{}, werrors.InvalidTaskProject(project)
}

// mergedRepoRange returns the repository that the project names and the commit range recorded for it when the task was
// integrated. A single-project task has one range, the task's own, whatever the project. A nil range means that none was
// recorded for the repository.
func mergedRepoRange(ctx context.Context, lifecycle *TaskLifecycle, task models.Task, project string) (string, *models.DiffRange, error) {
	extras, err := lifecycle.extraProjects(ctx, task.ID)
	if err != nil {
		return "", nil, err
	}
	if len(extras) == 0 {
		workspace, err := lifecycle.Workspace(ctx, task.WorkspaceID)
		if err != nil {
			return "", nil, err
		}
		return workspace.Path, task.DiffRange, nil
	}
	repos, _, err := lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return "", nil, err
	}
	repo, err := TaskRepoFor(repos, project)
	if err != nil {
		return "", nil, err
	}
	if repo.WorkspaceID == task.WorkspaceID {
		return repo.RepoPath, task.DiffRange, nil
	}
	for _, extra := range extras {
		if extra.WorkspaceID == repo.WorkspaceID {
			return repo.RepoPath, extra.DiffRange, nil
		}
	}
	return repo.RepoPath, nil, nil
}

// resolveTaskRepo returns the repository of the task that the project names.
func resolveTaskRepo(ctx context.Context, lifecycle *TaskLifecycle, task models.Task, project string) (TaskRepo, error) {
	repos, _, err := lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return TaskRepo{}, err
	}
	return TaskRepoFor(repos, project)
}

// MergeTask integrates the branch of a task into its base after the manual review, and removes the
// worktree. A conflict leaves the task in Conflict with its worktree. When the task has an open merge
// request in the provider, that request is merged remotely (after pushing the pending changes) instead.
// When the request was already merged in the provider, nothing is merged locally: it would conflict.
type MergeTask struct {
	lifecycle  *TaskLifecycle
	worktrees  outbound.Worktree
	successors inbound.SuccessorTrigger
	remote     outbound.RemoteMerge
}

// NewMergeTask builds the use case. The successor trigger and the remote merge are optional: nil means
// the task has no graph successors to start, or no provider to merge through.
func NewMergeTask(lifecycle *TaskLifecycle, worktrees outbound.Worktree, successors inbound.SuccessorTrigger, remote outbound.RemoteMerge) *MergeTask {
	return &MergeTask{lifecycle: lifecycle, worktrees: worktrees, successors: successors, remote: remote}
}

// Execute integrates the task and returns the outcome of the merge.
func (u *MergeTask) Execute(ctx context.Context, id models.TaskID) (models.MergeOutcome, error) {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return models.MergeOutcome{}, err
	}
	if !task.Status.CanMerge() {
		return models.MergeOutcome{}, invalidState("integrar", task.Status)
	}
	// A multi-project task integrates each of its repositories on its own (see mergeContainer).
	repos, container, err := u.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return models.MergeOutcome{}, err
	}
	if container {
		return u.mergeContainer(ctx, id, task, repos)
	}
	workspace, err := u.lifecycle.Workspace(ctx, task.WorkspaceID)
	if err != nil {
		return models.MergeOutcome{}, err
	}
	// A node task is merged only once its result is on this PC: nothing is pinned or merged before that.
	if err := u.lifecycle.RequireResultSynced(ctx, task); err != nil {
		return models.MergeOutcome{}, err
	}
	branch, err := taskBranchRef(task)
	if err != nil {
		return models.MergeOutcome{}, err
	}
	message := "Merge tarea pi: " + task.Title
	// Pinning the range is best effort: a failure does not stop the merge, it only leaves a note.
	pinRef := "refs/iworkflow/tasks/" + id.String()
	var notes []string
	rng, pinErr := u.worktrees.PinRange(ctx, workspace.Path, task.BaseBranch, branch, pinRef)
	var pinned *models.DiffRange
	if pinErr != nil {
		notes = append(notes, fmt.Sprintf("no se pudo fijar el rango del diff: %v", pinErr))
	} else {
		pinned = &rng
	}
	skipLocalMerge := false
	if u.remote != nil {
		outcome, err := u.remote.MergeOpenRequest(ctx, id.String())
		if err != nil {
			return models.MergeOutcome{}, err
		}
		// A request merged beforehand on the provider must not be merged again locally: it would conflict.
		skipLocalMerge = outcome == outbound.RemoteMerged || outcome == outbound.RemoteAlreadyMerged
	}
	outcome := models.MergedOutcome()
	if !skipLocalMerge {
		outcome, err = u.worktrees.Merge(ctx, workspace.Path, task.BaseBranch, branch, message)
		if err != nil {
			return models.MergeOutcome{}, err
		}
	}
	if outcome.Conflict {
		detail := "conflictos en: " + strings.Join(outcome.Files, ", ")
		if err := u.lifecycle.Transition(ctx, id, models.StatusConflict, &detail); err != nil {
			return models.MergeOutcome{}, err
		}
		return outcome, nil
	}
	// The merge is done (locally or on the provider) and cannot be undone: the rest runs detached from the request, so a
	// closed tab cannot leave the task awaiting review with its branch already merged.
	detached := context.WithoutCancel(ctx)
	if pinned != nil {
		if err := u.lifecycle.Repository().RecordDiffRange(detached, id, *pinned); err != nil {
			notes = append(notes, fmt.Sprintf("no se pudo guardar el rango del diff: %v", err))
		}
	}
	if err := u.lifecycle.RemoveWorktrees(detached, u.worktrees, task); err != nil {
		notes = append(notes, fmt.Sprintf("integrada, pero no se pudo limpiar: %v", err))
	}
	var errorText *string
	if len(notes) > 0 {
		joined := strings.Join(notes, "; ")
		errorText = &joined
	}
	if err := u.lifecycle.Transition(detached, id, models.StatusMerged, errorText); err != nil {
		return models.MergeOutcome{}, fmt.Errorf("integrada, pero no se pudo guardar el estado: %w", err)
	}
	// The background loop would cover a missed trigger; a failure here does not undo the merge.
	if u.successors != nil {
		if _, err := u.successors.Trigger(detached); err != nil {
			slog.Warn("could not evaluate the graph after integrating the task", "task_id", id.String(), "error", err)
		}
	}
	return outcome, nil
}

// mergeContainer integrates every repository of a multi-project task, in the order of TaskRepos: the primary first.
// Before a repository is merged its range is pinned (best effort) and stored: the primary through RecordDiffRange, an
// extra project through RecordRange. A range stored by an earlier attempt is kept and not pinned again, because the
// branch may already sit in its base; a conflict drops the range of its repository (its merge did not happen), so the
// retry pins it again. After a clean merge an extra project is marked merged with its range. A failed
// write or mark stops the merge before the repository it concerns is merged, or before the next one: the task waits in
// conflict with a note that lists the repositories integrated, the one that stopped and the pending ones, and nothing
// is removed. A retry skips the extra projects already marked merged. Only when every repository is merged are the
// worktrees and the container removed. Before a repository is merged locally, its own merge request is merged on the
// provider when it has an open one (see RemoteMerge.MergeOpenRequestFor): a request merged or already carrying the
// branch skips the local merge of that repository, exactly as for a single-project task, so a retry after a stop never
// merges a request twice. A failing provider call stops like a failed write.
func (u *MergeTask) mergeContainer(ctx context.Context, id models.TaskID, task models.Task, repos []TaskRepo) (models.MergeOutcome, error) {
	// A node task is merged only once every repository of it has its result here, so no repository is merged alone.
	if err := u.lifecycle.RequireResultSynced(ctx, task); err != nil {
		return models.MergeOutcome{}, err
	}
	branch, err := taskBranchRef(task)
	if err != nil {
		return models.MergeOutcome{}, err
	}
	// Once a repository is merged the rest runs detached from the request, so a closed tab cannot leave the task half
	// integrated.
	detached := context.WithoutCancel(ctx)
	extras, err := u.lifecycle.extraProjects(detached, id)
	if err != nil {
		return models.MergeOutcome{}, err
	}
	projects := make(map[string]models.TaskProject, len(extras))
	for _, project := range extras {
		projects[project.WorkspaceID] = project
	}
	message := "Merge tarea pi: " + task.Title
	pinRef := "refs/iworkflow/tasks/" + id.String()
	var notes []string
	var integrated []string
	for index, repo := range repos {
		label := filepath.Base(repo.WorktreePath)
		project := projects[repo.WorkspaceID]
		if index > 0 && project.Merged {
			integrated = append(integrated, label)
			continue
		}
		// The range stored by an earlier attempt is kept: pinning the branch again after its merge would record an empty range.
		known := task.DiffRange
		if index > 0 {
			known = project.DiffRange
		}
		rng := known
		if known == nil {
			pinned, pinErr := u.worktrees.PinRange(detached, repo.RepoPath, repo.BaseBranch, branch, pinRef)
			if pinErr != nil {
				notes = append(notes, fmt.Sprintf("no se pudo fijar el rango del diff de %s: %v", label, pinErr))
			} else {
				rng = &pinned
				if err := u.recordRange(detached, id, index, repo.WorkspaceID, pinned); err != nil {
					if stopErr := u.stopContainerMerge(detached, id, notes, integrated, "no se pudo guardar el rango de "+label+": "+err.Error(), repos[index:]); stopErr != nil {
						return models.MergeOutcome{}, stopErr
					}
					return models.MergeOutcome{}, fmt.Errorf("no se pudo guardar el rango de %s: %w", label, err)
				}
			}
		}
		skipLocalMerge := false
		if u.remote != nil {
			remoteOutcome, remoteErr := u.remote.MergeOpenRequestFor(detached, id.String(), repo.WorkspaceID)
			if remoteErr != nil {
				if stopErr := u.stopContainerMerge(detached, id, notes, integrated, "error en la solicitud de integración de "+label+": "+remoteErr.Error(), repos[index+1:]); stopErr != nil {
					return models.MergeOutcome{}, stopErr
				}
				return models.MergeOutcome{}, remoteErr
			}
			// A request merged beforehand on the provider must not be merged again locally: it would conflict.
			skipLocalMerge = remoteOutcome == outbound.RemoteMerged || remoteOutcome == outbound.RemoteAlreadyMerged
		}
		outcome := models.MergedOutcome()
		var err error
		if !skipLocalMerge {
			outcome, err = u.worktrees.Merge(detached, repo.RepoPath, repo.BaseBranch, branch, message)
		}
		if err != nil {
			if stopErr := u.stopContainerMerge(detached, id, notes, integrated, "error en "+label+": "+err.Error(), repos[index+1:]); stopErr != nil {
				return models.MergeOutcome{}, stopErr
			}
			return models.MergeOutcome{}, err
		}
		if outcome.Conflict {
			// The merge did not happen and the base is untouched, so the range stored for this repository is dropped: the
			// retry pins it again, since the branch may gain commits meanwhile. A failed drop is named in the note.
			problem := "conflictos en " + label + ": " + strings.Join(outcome.Files, ", ")
			if err := u.clearRange(detached, id, index, repo.WorkspaceID); err != nil {
				problem += "; no se pudo borrar el rango guardado de " + label + ": " + err.Error()
			}
			if stopErr := u.stopContainerMerge(detached, id, notes, integrated, problem, repos[index+1:]); stopErr != nil {
				return models.MergeOutcome{}, stopErr
			}
			return outcome, nil
		}
		integrated = append(integrated, label)
		if index == 0 {
			continue
		}
		if err := u.lifecycle.markProjectMerged(detached, id, repo.WorkspaceID, rng); err != nil {
			if stopErr := u.stopContainerMerge(detached, id, notes, integrated, "no se pudo guardar el estado de "+label+": "+err.Error(), repos[index+1:]); stopErr != nil {
				return models.MergeOutcome{}, stopErr
			}
			return models.MergeOutcome{}, fmt.Errorf("no se pudo guardar el estado de %s: %w", label, err)
		}
	}
	if err := u.lifecycle.RemoveWorktrees(detached, u.worktrees, task); err != nil {
		notes = append(notes, fmt.Sprintf("integrada, pero no se pudo limpiar: %v", err))
	}
	var errorText *string
	if len(notes) > 0 {
		joined := strings.Join(notes, "; ")
		errorText = &joined
	}
	if err := u.lifecycle.Transition(detached, id, models.StatusMerged, errorText); err != nil {
		return models.MergeOutcome{}, fmt.Errorf("integrada, pero no se pudo guardar el estado: %w", err)
	}
	if u.successors != nil {
		if _, err := u.successors.Trigger(detached); err != nil {
			slog.Warn("could not evaluate the graph after integrating the task", "task_id", id.String(), "error", err)
		}
	}
	return models.MergedOutcome(), nil
}

// recordRange stores the range of the repository at index before that repository is merged: the primary through
// RecordDiffRange, an extra project through RecordRange.
func (u *MergeTask) recordRange(ctx context.Context, id models.TaskID, index int, workspaceID string, rng models.DiffRange) error {
	if index == 0 {
		return u.lifecycle.Repository().RecordDiffRange(ctx, id, rng)
	}
	return u.lifecycle.recordProjectRange(ctx, id, workspaceID, rng)
}

// clearRange drops the range stored for the repository at index after its merge conflicted: the primary through
// ClearDiffRange, an extra project through ClearRange.
func (u *MergeTask) clearRange(ctx context.Context, id models.TaskID, index int, workspaceID string) error {
	if index == 0 {
		return u.lifecycle.Repository().ClearDiffRange(ctx, id)
	}
	return u.lifecycle.clearProjectRange(ctx, id, workspaceID)
}

// stopContainerMerge leaves a multi-project task in conflict after its merge stopped at one repository. The note says what
// stopped it, which repositories are integrated and which are pending; nothing is removed, so a retry can resume.
func (u *MergeTask) stopContainerMerge(ctx context.Context, id models.TaskID, notes []string, integrated []string, problem string, pending []TaskRepo) error {
	labels := make([]string, 0, len(pending))
	for _, repo := range pending {
		labels = append(labels, filepath.Base(repo.WorktreePath))
	}
	detail := "integración parcial: " + problem + ". Integradas: " + listOrNone(integrated) + ". Pendientes: " + listOrNone(labels)
	if len(notes) > 0 {
		detail += ". " + strings.Join(notes, "; ")
	}
	return u.lifecycle.Transition(ctx, id, models.StatusConflict, &detail)
}

// listOrNone joins the items of a note, or says that there are none.
func listOrNone(items []string) string {
	if len(items) == 0 {
		return "ninguna"
	}
	return strings.Join(items, ", ")
}

// SweepOrphanWorktrees deletes the folders under the worktrees root that no open task owns. It runs at
// start-up. The keep set is every open task's worktree path: closed tasks and tasks unknown to the database
// are the leftovers.
type SweepOrphanWorktrees struct {
	repository outbound.TaskRepository
	worktrees  outbound.Worktree
}

// NewSweepOrphanWorktrees builds the use case.
func NewSweepOrphanWorktrees(repository outbound.TaskRepository, worktrees outbound.Worktree) *SweepOrphanWorktrees {
	return &SweepOrphanWorktrees{repository: repository, worktrees: worktrees}
}

// Execute sweeps the leftovers and returns how many folders were deleted.
func (u *SweepOrphanWorktrees) Execute(ctx context.Context) (int, error) {
	var open []models.TaskStatus
	for _, status := range models.AllTaskStatuses {
		if !status.IsClosed() {
			open = append(open, status)
		}
	}
	tasks, err := u.repository.ListByStatus(ctx, open)
	if err != nil {
		return 0, err
	}
	keep := make([]string, 0, len(tasks))
	for _, task := range tasks {
		if task.WorktreePath != "" {
			keep = append(keep, task.WorktreePath)
		}
	}
	return u.worktrees.SweepOrphans(ctx, keep)
}

// ListWorkspaceBranches returns the branches of a workspace repository, to base a task on.
type ListWorkspaceBranches struct {
	lifecycle *TaskLifecycle
	worktrees outbound.Worktree
}

// NewListWorkspaceBranches builds the use case.
func NewListWorkspaceBranches(lifecycle *TaskLifecycle, worktrees outbound.Worktree) *ListWorkspaceBranches {
	return &ListWorkspaceBranches{lifecycle: lifecycle, worktrees: worktrees}
}

// Execute lists the branches of the workspace.
func (u *ListWorkspaceBranches) Execute(ctx context.Context, workspaceID string) ([]models.BranchOption, error) {
	workspace, err := u.lifecycle.Workspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return u.worktrees.ListBranches(ctx, workspace.Path)
}

// Refresh fetches the remotes of the workspace repository so a later Execute sees the current remote branches.
func (u *ListWorkspaceBranches) Refresh(ctx context.Context, workspaceID string) error {
	workspace, err := u.lifecycle.Workspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	return u.worktrees.RefreshRemotes(ctx, workspace.Path)
}
