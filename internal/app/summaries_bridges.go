package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	codehostingmodels "iworkflow/internal/modules/code_hosting/domain/models"
	jiramodels "iworkflow/internal/modules/jira/domain/models"
	summariesoutbound "iworkflow/internal/modules/summaries/domain/ports/outbound"
	taskserrors "iworkflow/internal/modules/tasks/domain/errors"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	workspaceserrors "iworkflow/internal/modules/workspaces/domain/errors"
	workspacesmodels "iworkflow/internal/modules/workspaces/domain/models"
)

// The summaries module reads tasks, changes and links only through the ports below, bound here: the module
// imports no other feature.

const (
	// summariesLinkTimeout bounds each external call that looks for the link of a task.
	summariesLinkTimeout = 10 * time.Second
	// summariesPageSize is the page of finished tasks read at a time (the use case clamps it to 100).
	summariesPageSize int64 = 100
	// summariesMergeRequestLabel is the label of a merge request link.
	summariesMergeRequestLabel = "MR"
)

var (
	_ summariesoutbound.TaskSource   = (*summariesTaskSource)(nil)
	_ summariesoutbound.LinkResolver = (*summariesLinkResolver)(nil)
	_ summariesoutbound.Explainer    = (*diffExplainerBridge)(nil)
)

// summariesActiveTasks lists the unfinished tasks (neither merged nor discarded).
type summariesActiveTasks interface {
	Execute(ctx context.Context, workspaceID *string) ([]tasksmodels.Task, error)
}

// summariesDoneTasks lists a page of the finished tasks (merged or discarded).
type summariesDoneTasks interface {
	Execute(ctx context.Context, workspaceID *string, limit int64, offset int64) ([]tasksmodels.Task, error)
}

// summariesGetTask loads one task; a task that does not exist is taskserrors.NotFound.
type summariesGetTask interface {
	Execute(ctx context.Context, id tasksmodels.TaskID) (tasksmodels.Task, error)
}

// summariesCommittedDiff gives the commits and the diff stat of a task against its base.
type summariesCommittedDiff interface {
	Execute(ctx context.Context, id tasksmodels.TaskID) (tasksmodels.TaskDiff, error)
}

// summariesWorkspaces gives the workspace of a task, which carries the folder a task without a worktree runs in.
type summariesWorkspaces interface {
	Execute(ctx context.Context, id workspacesmodels.WorkspaceID) (workspacesmodels.Workspace, error)
}

// summariesTaskSource gives the summaries module its tasks. It lists both the unfinished and the finished tasks,
// since the summary covers the tasks done and the tasks in progress.
type summariesTaskSource struct {
	active     summariesActiveTasks
	done       summariesDoneTasks
	get        summariesGetTask
	diff       summariesCommittedDiff
	workspaces summariesWorkspaces
}

// List returns every task that has a folder to run an agent in. A task whose folder cannot be found is skipped.
func (s *summariesTaskSource) List(ctx context.Context) ([]summariesoutbound.TaskInfo, error) {
	tasks, err := s.allTasks(ctx)
	if err != nil {
		return nil, err
	}
	workspacePaths := map[string]string{}
	infos := make([]summariesoutbound.TaskInfo, 0, len(tasks))
	for _, task := range tasks {
		dir, err := s.taskDir(ctx, task, workspacePaths)
		if err != nil {
			return nil, err
		}
		if dir == "" {
			continue
		}
		infos = append(infos, summariesTaskInfo(task, dir))
	}
	return infos, nil
}

// Get returns one task with the folder an agent runs in; its Dir is empty when it has none. A malformed identifier or
// a task that does not exist is not found, with no error.
func (s *summariesTaskSource) Get(ctx context.Context, taskID string) (summariesoutbound.TaskInfo, bool, error) {
	id, err := uuid.Parse(taskID)
	if err != nil {
		return summariesoutbound.TaskInfo{}, false, nil
	}
	task, err := s.get.Execute(ctx, tasksmodels.TaskIDFromUUID(id))
	if errors.Is(err, taskserrors.NotFound("")) {
		return summariesoutbound.TaskInfo{}, false, nil
	}
	if err != nil {
		return summariesoutbound.TaskInfo{}, false, fmt.Errorf("load task %s: %w", taskID, err)
	}
	dir, err := s.taskDir(ctx, task, map[string]string{})
	if err != nil {
		return summariesoutbound.TaskInfo{}, false, err
	}
	return summariesTaskInfo(task, dir), true, nil
}

// summariesTaskInfo is the view of a task the summaries module reads.
func summariesTaskInfo(task tasksmodels.Task, dir string) summariesoutbound.TaskInfo {
	return summariesoutbound.TaskInfo{
		ID:        task.ID.String(),
		Title:     task.Title,
		Prompt:    task.Prompt,
		Status:    task.Status.String(),
		UpdatedAt: task.UpdatedAt,
		Dir:       dir,
	}
}

// allTasks reads the unfinished tasks, then every page of the finished ones.
func (s *summariesTaskSource) allTasks(ctx context.Context) ([]tasksmodels.Task, error) {
	active, err := s.active.Execute(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("list the unfinished tasks: %w", err)
	}
	tasks := append([]tasksmodels.Task{}, active...)
	for offset := int64(0); ; offset += summariesPageSize {
		page, err := s.done.Execute(ctx, nil, summariesPageSize, offset)
		if err != nil {
			return nil, fmt.Errorf("list the finished tasks: %w", err)
		}
		tasks = append(tasks, page...)
		if int64(len(page)) < summariesPageSize {
			return tasks, nil
		}
	}
}

// taskDir is the worktree of the task when it exists, else the folder of its workspace. An empty result means the
// task has no folder an agent can run in.
func (s *summariesTaskSource) taskDir(ctx context.Context, task tasksmodels.Task, workspacePaths map[string]string) (string, error) {
	if isDir(task.WorktreePath) {
		return task.WorktreePath, nil
	}
	workspaceUUID, err := uuid.Parse(task.WorkspaceID)
	if err != nil {
		return "", nil
	}
	path, known := workspacePaths[task.WorkspaceID]
	if !known {
		workspace, err := s.workspaces.Execute(ctx, workspacesmodels.WorkspaceIDFromUUID(workspaceUUID))
		switch {
		case errors.Is(err, workspaceserrors.NotFound("")):
			path = ""
		case err != nil:
			return "", fmt.Errorf("find the workspace of task %s: %w", task.ID.String(), err)
		default:
			path = workspace.Path
		}
		workspacePaths[task.WorkspaceID] = path
	}
	if isDir(path) {
		return path, nil
	}
	return "", nil
}

// Changes returns the commit messages of the task followed by its diff stat. The patch is never included.
func (s *summariesTaskSource) Changes(ctx context.Context, taskID string) (string, error) {
	id, err := uuid.Parse(taskID)
	if err != nil {
		return "", fmt.Errorf("parse task id %q: %w", taskID, err)
	}
	diff, err := s.diff.Execute(ctx, tasksmodels.TaskIDFromUUID(id))
	if err != nil {
		return "", fmt.Errorf("committed diff of task %s: %w", taskID, err)
	}
	if len(diff.Commits) == 0 && diff.Stat == "" {
		return "", nil
	}
	return strings.Join(diff.Commits, "\n") + "\n" + diff.Stat, nil
}

// summariesJiraIssue finds the Jira issue linked to a task; nil means it has none.
type summariesJiraIssue interface {
	Execute(ctx context.Context, taskID string) (*jiramodels.Issue, error)
}

// summariesMergeRequest reads the merge request of a task.
type summariesMergeRequest interface {
	Execute(ctx context.Context, taskID string) (*codehostingmodels.MergeRequestStatus, error)
}

// summariesLinkResolver links a task to its Jira issue and, when it has none, to its merge request. Each lookup has
// its own timeout; a failing or empty lookup falls through to the next source.
type summariesLinkResolver struct {
	jira    summariesJiraIssue
	merge   summariesMergeRequest
	timeout time.Duration
}

func newSummariesLinkResolver(jira summariesJiraIssue, merge summariesMergeRequest) *summariesLinkResolver {
	return &summariesLinkResolver{jira: jira, merge: merge, timeout: summariesLinkTimeout}
}

// Resolve returns the Jira issue of the task, else its merge request, else the zero Link with no error.
func (r *summariesLinkResolver) Resolve(ctx context.Context, taskID string) (summariesoutbound.Link, error) {
	if link, found := r.jiraLink(ctx, taskID); found {
		return link, nil
	}
	if link, found := r.mergeRequestLink(ctx, taskID); found {
		return link, nil
	}
	return summariesoutbound.Link{}, nil
}

func (r *summariesLinkResolver) jiraLink(ctx context.Context, taskID string) (summariesoutbound.Link, bool) {
	callCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	issue, err := r.jira.Execute(callCtx, taskID)
	if err != nil || issue == nil || issue.Key() == "" || issue.Remote.URL == "" {
		return summariesoutbound.Link{}, false
	}
	return summariesoutbound.Link{Label: issue.Key(), URL: issue.Remote.URL}, true
}

func (r *summariesLinkResolver) mergeRequestLink(ctx context.Context, taskID string) (summariesoutbound.Link, bool) {
	callCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	status, err := r.merge.Execute(callCtx, taskID)
	if err != nil || status == nil || status.MergeRequest.WebURL == "" {
		return summariesoutbound.Link{}, false
	}
	return summariesoutbound.Link{Label: summariesMergeRequestLabel, URL: status.MergeRequest.WebURL}, true
}

// isDir reports whether path is an existing folder.
func isDir(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
