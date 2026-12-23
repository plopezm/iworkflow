package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	agentsettingsmodels "iworkflow/internal/modules/agent_settings/domain/models"
	agentsettingsoutbound "iworkflow/internal/modules/agent_settings/domain/ports/outbound"
	codehostingmodels "iworkflow/internal/modules/code_hosting/domain/models"
	jiramodels "iworkflow/internal/modules/jira/domain/models"
	summariesoutbound "iworkflow/internal/modules/summaries/domain/ports/outbound"
	hooksoutbound "iworkflow/internal/modules/task_hooks/domain/ports/outbound"
	tasksapp "iworkflow/internal/modules/tasks/application"
	taskserrors "iworkflow/internal/modules/tasks/domain/errors"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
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
	_ summariesoutbound.ReplySource  = (*summariesReplySource)(nil)
	_ summariesoutbound.AgentRunner  = (*summariesAgent)(nil)
	_ summariesoutbound.AgentCatalog = (*summariesAgentCatalog)(nil)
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
	workspaces summariesWorkspaces
}

// List returns every task that has a folder to run an agent in. A task whose folder cannot be found is skipped.
func (s *summariesTaskSource) List(ctx context.Context) ([]summariesoutbound.TaskInfo, error) {
	tasks, err := s.allTasks(ctx)
	if err != nil {
		return nil, err
	}
	workspaces := map[string]summariesWorkspace{}
	infos := make([]summariesoutbound.TaskInfo, 0, len(tasks))
	for _, task := range tasks {
		dir, name, err := s.taskDir(ctx, task, workspaces)
		if err != nil {
			return nil, err
		}
		if dir == "" {
			continue
		}
		infos = append(infos, summariesTaskInfo(task, dir, name))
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
	dir, name, err := s.taskDir(ctx, task, map[string]summariesWorkspace{})
	if err != nil {
		return summariesoutbound.TaskInfo{}, false, err
	}
	return summariesTaskInfo(task, dir, name), true, nil
}

// summariesTaskInfo is the view of a task the summaries module reads.
func summariesTaskInfo(task tasksmodels.Task, dir string, workspace string) summariesoutbound.TaskInfo {
	return summariesoutbound.TaskInfo{
		ID:        task.ID.String(),
		Title:     task.Title,
		Prompt:    task.Prompt,
		Status:    task.Status.String(),
		UpdatedAt: task.UpdatedAt,
		Workspace: workspace,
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

// summariesWorkspace is what the summaries need of a workspace: its folder and its name.
type summariesWorkspace struct {
	path string
	name string
}

// taskDir is the worktree of the task when it exists, else the folder of its workspace, together with the name of the
// workspace. An empty folder means the task has none an agent can run in.
func (s *summariesTaskSource) taskDir(ctx context.Context, task tasksmodels.Task, cache map[string]summariesWorkspace) (string, string, error) {
	// A task on an irelay node has its folder on the node: neither its worktree path nor the workspace folder of this PC is
	// its folder, so no agent runs here for it.
	if task.IsRemote() {
		return "", "", nil
	}
	workspaceUUID, err := uuid.Parse(task.WorkspaceID)
	if err != nil {
		if isDir(task.WorktreePath) {
			return task.WorktreePath, "", nil
		}
		return "", "", nil
	}
	found, known := cache[task.WorkspaceID]
	if !known {
		workspace, err := s.workspaces.Execute(ctx, workspacesmodels.WorkspaceIDFromUUID(workspaceUUID))
		switch {
		case errors.Is(err, workspaceserrors.NotFound("")):
			found = summariesWorkspace{}
		case err != nil:
			return "", "", fmt.Errorf("find the workspace of task %s: %w", task.ID.String(), err)
		default:
			found = summariesWorkspace{path: workspace.Path, name: workspace.Name}
		}
		cache[task.WorkspaceID] = found
	}
	if isDir(task.WorktreePath) {
		return task.WorktreePath, found.name, nil
	}
	if isDir(found.path) {
		return found.path, found.name, nil
	}
	return "", found.name, nil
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

// summariesTaskEvents reads the history of a task, as the tasks module records it.
type summariesTaskEvents interface {
	Execute(ctx context.Context, id tasksmodels.TaskID, afterSeq *int64) ([]tasksmodels.TaskEvent, error)
}

// summariesReplySource gives the summaries module the messages the agent of a task wrote, read from the history of
// the task. flush waits until the events the agents reported are persisted, so the last message of a task that has
// just finished is in the history.
type summariesReplySource struct {
	events summariesTaskEvents
	flush  func()
}

func newSummariesReplySource(repository tasksoutbound.TaskRepository, flush func()) *summariesReplySource {
	return &summariesReplySource{events: tasksapp.NewGetTaskEvents(repository), flush: flush}
}

// AssistantReplies returns the non-empty texts of the agent messages of the task, oldest first. A malformed
// identifier is an error.
func (s *summariesReplySource) AssistantReplies(ctx context.Context, taskID string) ([]string, error) {
	id, err := uuid.Parse(taskID)
	if err != nil {
		return nil, fmt.Errorf("parse task id %q: %w", taskID, err)
	}
	s.flush()
	events, err := s.events.Execute(ctx, tasksmodels.TaskIDFromUUID(id), nil)
	if err != nil {
		return nil, fmt.Errorf("read the events of task %s: %w", taskID, err)
	}
	texts := []string{}
	for _, event := range events {
		kind, ok := event.Kind.(tasksmodels.AgentEventKind)
		if !ok {
			continue
		}
		message, ok := kind.Event.(tasksmodels.AssistantMessage)
		if !ok || strings.TrimSpace(message.Text) == "" {
			continue
		}
		texts = append(texts, message.Text)
	}
	return texts, nil
}

// summariesAgent runs the agent that describes a task, in an ephemeral session of the task hooks. The run uses the
// agent and model chosen for the summaries; an empty choice falls back to the default agent of the workspace.
type summariesAgent struct {
	session hooksoutbound.AgentSession
}

// Run sends the prompt to a new session that runs in dir, with the agent of choice, and returns its last answer.
func (a *summariesAgent) Run(ctx context.Context, dir string, prompt string, choice summariesoutbound.AgentChoice) (string, error) {
	result, err := a.session.Run(ctx, hooksoutbound.AgentSessionRequest{Dir: dir, Prompt: prompt, Runtime: choice.Runtime, Model: choice.Model, Thinking: choice.Thinking})
	if err != nil {
		return "", fmt.Errorf("run the summary agent: %w", err)
	}
	if result.Failed {
		return "", fmt.Errorf("the summary agent failed: %s", result.FailureReason)
	}
	return result.Text, nil
}

// isDir reports whether path is an existing folder.
func isDir(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// summariesRuntimeLister lists the installed agent runtimes.
type summariesRuntimeLister interface {
	Execute(ctx context.Context) []agentsettingsmodels.AgentRuntime
}

// summariesAgentCatalog offers the summaries the agents that can run a session of the task hooks and their models.
type summariesAgentCatalog struct {
	runtimes summariesRuntimeLister
	models   agentsettingsoutbound.ModelCatalogPort
}

// Runtimes returns the installed agents the hook sessions support.
func (c *summariesAgentCatalog) Runtimes(ctx context.Context) ([]string, error) {
	runtimes := []string{}
	for _, runtime := range c.runtimes.Execute(ctx) {
		if supportsHookRuntime(runtime) {
			runtimes = append(runtimes, string(runtime))
		}
	}
	return runtimes, nil
}

// Thinking returns the effort levels the runtime supports, as their identifiers. An unknown runtime has none.
func (c *summariesAgentCatalog) Thinking(_ context.Context, runtime string) ([]string, error) {
	parsed, err := agentsettingsmodels.ParseAgentRuntime(runtime)
	if err != nil {
		return []string{}, nil //nolint:nilerr // an unknown runtime simply has no levels
	}
	levels := agentsettingsmodels.SupportedBy(parsed)
	values := make([]string, 0, len(levels))
	for _, level := range levels {
		values = append(values, string(level))
	}
	return values, nil
}

// Models returns the models of the runtime as "provider/model", or just the id when it has no provider. An unknown
// runtime has none.
func (c *summariesAgentCatalog) Models(ctx context.Context, runtime string) ([]string, error) {
	parsed, err := agentsettingsmodels.ParseAgentRuntime(runtime)
	if err != nil {
		return []string{}, nil //nolint:nilerr // an unknown runtime simply has no models
	}
	refs, err := c.models.List(ctx, parsed)
	if err != nil {
		return nil, fmt.Errorf("list the models of %s: %w", runtime, err)
	}
	models := make([]string, 0, len(refs))
	for _, ref := range refs {
		if ref.Provider == "" {
			models = append(models, ref.Model)
			continue
		}
		models = append(models, ref.Provider+"/"+ref.Model)
	}
	return models, nil
}
