//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package app

import (
	"context"
	"errors"
	"fmt"
	openwitherrors "iworkflow/internal/modules/open_with/domain/errors"
	openwithmodels "iworkflow/internal/modules/open_with/domain/models"
	openwithoutbound "iworkflow/internal/modules/open_with/domain/ports/outbound"
	prefsapp "iworkflow/internal/modules/preferences/application"
	prefserrors "iworkflow/internal/modules/preferences/domain/errors"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"iworkflow/internal/core/notify"

	"iworkflow/internal/core/relayproto"
	agentsettingsapp "iworkflow/internal/modules/agent_settings/application"
	agentsettingserrors "iworkflow/internal/modules/agent_settings/domain/errors"
	agentsettingsmodels "iworkflow/internal/modules/agent_settings/domain/models"
	agentsettingsoutbound "iworkflow/internal/modules/agent_settings/domain/ports/outbound"
	agentsettingscomponents "iworkflow/internal/modules/agent_settings/presentation/components"
	agentsfileserrors "iworkflow/internal/modules/agents_files/domain/errors"
	agentsfilesmodels "iworkflow/internal/modules/agents_files/domain/models"
	agentsfilesoutbound "iworkflow/internal/modules/agents_files/domain/ports/outbound"
	agentsfilesdi "iworkflow/internal/modules/agents_files/infrastructure/di"
	codehostingmodels "iworkflow/internal/modules/code_hosting/domain/models"
	codehostinginbound "iworkflow/internal/modules/code_hosting/domain/ports/inbound"
	codehostingoutbound "iworkflow/internal/modules/code_hosting/domain/ports/outbound"
	codehostingcomponents "iworkflow/internal/modules/code_hosting/presentation/components"
	jiraerrors "iworkflow/internal/modules/jira/domain/errors"
	jiramodels "iworkflow/internal/modules/jira/domain/models"
	jiraoutbound "iworkflow/internal/modules/jira/domain/ports/outbound"
	projecttreeapp "iworkflow/internal/modules/project_tree/application"
	projecttreeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	projecttreemodels "iworkflow/internal/modules/project_tree/domain/models"
	projecttreeoutbound "iworkflow/internal/modules/project_tree/domain/ports/outbound"
	tasksapp "iworkflow/internal/modules/tasks/application"
	taskserrors "iworkflow/internal/modules/tasks/domain/errors"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
	tasksinbound "iworkflow/internal/modules/tasks/infrastructure/adapters/inbound"
	terminalerrors "iworkflow/internal/modules/terminal/domain/errors"
	terminalmodels "iworkflow/internal/modules/terminal/domain/models"
	terminaloutbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
	terminalresolver "iworkflow/internal/modules/terminal/infrastructure/adapters/outbound/resolver"
	workspacesapp "iworkflow/internal/modules/workspaces/application"
	workspaceserrors "iworkflow/internal/modules/workspaces/domain/errors"
	workspacesmodels "iworkflow/internal/modules/workspaces/domain/models"
	workspacesoutbound "iworkflow/internal/modules/workspaces/domain/ports/outbound"
	workspacesinbound "iworkflow/internal/modules/workspaces/infrastructure/adapters/inbound"

	wgapp "iworkflow/internal/modules/workspace_groups/application"
	wgmodels "iworkflow/internal/modules/workspace_groups/domain/models"
	wginbound "iworkflow/internal/modules/workspace_groups/infrastructure/adapters/inbound"
)

// projectLookup presents the workspaces as the projects an AGENTS.md can be installed in. The
// workspaces module needs the agents_files module and the other way round, so the lookup is built
// before both and bound to the workspaces use cases once they exist (see New).
type projectLookup struct {
	list *workspacesapp.ListWorkspaces
	get  *workspacesapp.GetWorkspace
}

var _ agentsfilesoutbound.ProjectLookup = (*projectLookup)(nil)

// List returns every workspace as a project.
func (p *projectLookup) List(ctx context.Context) ([]agentsfilesmodels.ProjectRef, error) {
	workspaces, err := p.list.Execute(ctx)
	if err != nil {
		return nil, fmt.Errorf("list workspaces as projects: %w", err)
	}
	projects := make([]agentsfilesmodels.ProjectRef, 0, len(workspaces))
	for _, workspace := range workspaces {
		projects = append(projects, projectOf(workspace))
	}
	return projects, nil
}

// Find returns the workspace with the given identifier as a project. An unknown identifier yields
// nil and no error, as the port requires.
func (p *projectLookup) Find(ctx context.Context, id string) (*agentsfilesmodels.ProjectRef, error) {
	workspaceID, err := workspacesmodels.ParseWorkspaceID(id)
	if err != nil {
		return nil, nil //nolint:nilnil // The port defines "unknown identifier" as nil and no error.
	}
	workspace, err := p.get.Execute(ctx, workspaceID)
	if errors.Is(err, workspaceserrors.NotFound("")) {
		return nil, nil //nolint:nilnil // The port defines "unknown identifier" as nil and no error.
	}
	if err != nil {
		return nil, fmt.Errorf("find workspace as project: %w", err)
	}
	project := projectOf(workspace)
	return &project, nil
}

// projectOf maps a workspace to the project view the agents_files module uses.
func projectOf(workspace workspacesmodels.Workspace) agentsfilesmodels.ProjectRef {
	return agentsfilesmodels.ProjectRef{
		ID:   workspace.ID.String(),
		Name: workspace.Name,
		Path: workspace.Path,
	}
}

// agentsFilesBridge gives the workspaces module the stored AGENTS.md files, as the outbound port
// defines them, through the agents_files module.
type agentsFilesBridge struct {
	module *agentsfilesdi.Module
}

var _ workspacesoutbound.AgentsFiles = (*agentsFilesBridge)(nil)

// ListOptions returns the stored AGENTS.md files a workspace can install.
func (b *agentsFilesBridge) ListOptions(ctx context.Context) ([]workspacesmodels.AgentsFileOption, error) {
	files, err := b.module.List.Execute(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents files: %w", err)
	}
	options := make([]workspacesmodels.AgentsFileOption, 0, len(files))
	for _, file := range files {
		options = append(options, workspacesmodels.AgentsFileOption{
			ID:          file.ID.String(),
			Description: file.Description,
		})
	}
	return options, nil
}

// Install writes the stored AGENTS.md into root. Errors are mapped to the workspaces error kinds.
func (b *agentsFilesBridge) Install(ctx context.Context, agentsFileID string, root string, overwrite bool) error {
	id, err := agentsfilesmodels.ParseAgentsFileID(agentsFileID)
	if err != nil {
		return workspaceserrors.AgentsFileNotFound(agentsFileID)
	}
	if _, err := b.module.Install.Execute(ctx, id, root, overwrite); err != nil {
		return mapAgentsFileError(err, agentsFileID, root)
	}
	return nil
}

// mapAgentsFileError translates an agents_files failure into the workspaces error the caller expects.
func mapAgentsFileError(err error, agentsFileID string, root string) error {
	switch {
	case errors.Is(err, agentsfileserrors.NotFound("")):
		return workspaceserrors.AgentsFileNotFound(agentsFileID)
	case errors.Is(err, agentsfileserrors.TargetExists("")):
		return workspaceserrors.AgentsFileTargetExists(root)
	default:
		return workspaceserrors.AgentsFile(err.Error())
	}
}

// findWorkspace returns the workspace with the given identifier, or nil and no error when it does not
// exist. The Rust resolvers (workspace_root_resolver and the terminal workspace lookup) treat a
// missing workspace the same way.
func findWorkspace(ctx context.Context, get *workspacesapp.GetWorkspace, id uuid.UUID) (*workspacesmodels.Workspace, error) {
	workspace, err := get.Execute(ctx, workspacesmodels.WorkspaceIDFromUUID(id))
	if errors.Is(err, workspaceserrors.NotFound("")) {
		return nil, nil //nolint:nilnil // The ports define "unknown identifier" as nil and no error.
	}
	if err != nil {
		return nil, fmt.Errorf("find workspace: %w", err)
	}
	return &workspace, nil
}

// workspaceRoots gives the project_tree module the root directory of a workspace. It mirrors
// workspace_root_resolver in src/app_state.rs.
type workspaceRoots struct {
	get *workspacesapp.GetWorkspace
}

var _ projecttreeoutbound.WorkspaceRootLookup = (*workspaceRoots)(nil)

// Find returns the root of the workspace, or nil when it does not exist.
func (w *workspaceRoots) Find(ctx context.Context, id uuid.UUID) (*projecttreemodels.WorkspaceRoot, error) {
	workspace, err := findWorkspace(ctx, w.get, id)
	if err != nil || workspace == nil {
		return nil, err
	}
	return &projecttreemodels.WorkspaceRoot{Name: workspace.Name, Path: workspace.Path}, nil
}

// workspaceTargets gives the terminal module the working directory of a workspace. It mirrors the
// workspace lookup of the Rust terminal feature.
func workspaceTargets(get *workspacesapp.GetWorkspace) terminalresolver.WorkspaceResolver {
	return func(ctx context.Context, id uuid.UUID) (*terminalmodels.WorkspaceTarget, error) {
		workspace, err := findWorkspace(ctx, get, id)
		if err != nil || workspace == nil {
			return nil, err
		}
		return &terminalmodels.WorkspaceTarget{Name: workspace.Name, Color: derefColor(workspace.Color), Path: workspace.Path}, nil
	}
}

// taskWorkspaceLookup gives the tasks module the workspaces its tasks belong to. It is built over the workspaces
// use cases, which exist before the tasks module does.
type taskWorkspaceLookup struct {
	get  *workspacesapp.GetWorkspace
	list *workspacesapp.ListWorkspaces
	// listRuntimes tells which agents exist. Without it no default agent is offered to the tasks.
	listRuntimes *agentsettingsapp.ListRuntimes
}

var _ tasksoutbound.WorkspaceLookup = (*taskWorkspaceLookup)(nil)

// Find returns the workspace, or nil and no error when it does not exist.
func (l *taskWorkspaceLookup) Find(ctx context.Context, workspaceID string) (*tasksmodels.WorkspaceRef, error) {
	id, err := uuid.Parse(workspaceID)
	if err != nil {
		return nil, nil //nolint:nilnil // The port defines "unknown identifier" as nil and no error.
	}
	workspace, err := findWorkspace(ctx, l.get, id)
	if err != nil || workspace == nil {
		return nil, err
	}
	ref := taskWorkspaceRef(*workspace)
	ref.DefaultRuntime = l.existingRuntime(ctx, workspace.DefaultRuntime)
	return &ref, nil
}

// existingRuntime keeps the default agent of a workspace only while that agent still exists. Otherwise it is
// nil, which makes every launch fall back to the chosen agent.
func (l *taskWorkspaceLookup) existingRuntime(ctx context.Context, runtime *string) *string {
	if runtime == nil || l.listRuntimes == nil {
		return nil
	}
	for _, installed := range l.listRuntimes.Execute(ctx) {
		if string(installed) == *runtime {
			return runtime
		}
	}
	return nil
}

// List returns every workspace. The default agent is only resolved by Find, which the launches use.
func (l *taskWorkspaceLookup) List(ctx context.Context) ([]tasksmodels.WorkspaceRef, error) {
	workspaces, err := l.list.Execute(ctx)
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	refs := make([]tasksmodels.WorkspaceRef, 0, len(workspaces))
	for _, workspace := range workspaces {
		refs = append(refs, taskWorkspaceRef(workspace))
	}
	return refs, nil
}

// taskWorkspaceRef maps a workspace to the view the tasks module uses.
func taskWorkspaceRef(workspace workspacesmodels.Workspace) tasksmodels.WorkspaceRef {
	return tasksmodels.WorkspaceRef{
		ID:         workspace.ID.String(),
		Name:       workspace.Name,
		Path:       workspace.Path,
		BaseBranch: workspace.BaseBranch,
		Color:      derefColor(workspace.Color),
	}
}

// derefColor reads an optional palette key; none is the empty string.
func derefColor(color *string) string {
	if color == nil {
		return ""
	}
	return *color
}

// workspaceRuntimes gives the workspaces module the agents a workspace can take as its default. The agent
// settings module is built after the workspaces one, so the list is bound once it exists (see New).
type workspaceRuntimes struct {
	list *agentsettingsapp.ListRuntimes
}

var _ workspacesoutbound.AgentRuntimes = (*workspaceRuntimes)(nil)
var _ workspacesoutbound.AgentRuntimesReadiness = (*workspaceRuntimes)(nil)

// Installed returns the identifiers of the agents that exist. Before the list is bound there are none.
func (b *workspaceRuntimes) Installed(ctx context.Context) []string {
	if b.list == nil {
		return []string{}
	}
	runtimes := b.list.Execute(ctx)
	ids := make([]string, 0, len(runtimes))
	for _, runtime := range runtimes {
		ids = append(ids, string(runtime))
	}
	return ids
}

// Ready reports whether Installed answers without waiting for a probe. Before the list is bound it does.
func (b *workspaceRuntimes) Ready(ctx context.Context) bool {
	if b.list == nil {
		return true
	}
	return b.list.Ready(ctx)
}

// workspaceTasksBridge gives the workspaces module the cascade that deletes the tasks of a workspace. The tasks
// module is built after the workspaces one, so the cascade is bound once it exists (see New).
type workspaceTasksBridge struct {
	deleteAll  *tasksapp.DeleteWorkspaceTasks
	unfinished *tasksapp.WorkspaceUnfinishedTasks
	// onDelete is told after the tasks of a workspace were deleted, while the workspace still exists. Nil tells nobody.
	onDelete func(ctx context.Context, workspaceID string)
}

var _ workspacesoutbound.WorkspaceTasks = (*workspaceTasksBridge)(nil)

// DeleteAll deletes the tasks of the workspace. A workspace with an active task is in use, as the Rust bridge maps it.
func (b *workspaceTasksBridge) DeleteAll(ctx context.Context, id workspacesmodels.WorkspaceID) error {
	err := b.deleteAll.DeleteAll(ctx, id.String())
	switch {
	case err == nil:
		if b.onDelete != nil {
			b.onDelete(ctx, id.String())
		}
		return nil
	case errors.Is(err, taskserrors.WorkspaceHasActiveTasks()):
		return workspaceserrors.InUse()
	default:
		return workspaceserrors.Repository(err.Error())
	}
}

// HasBlocking reports whether the workspace has unfinished tasks: a task that is neither merged nor discarded
// blocks a change of the workspace path, backlog included.
func (b *workspaceTasksBridge) HasBlocking(ctx context.Context, id workspacesmodels.WorkspaceID) (bool, error) {
	blocked, err := b.unfinished.HasUnfinished(ctx, id.String())
	if err != nil {
		return false, workspaceserrors.Repository(err.Error())
	}
	return blocked, nil
}

// taskTarget finds the worktree of a task, as task_target in src/app_state.rs does: a task has a target while it has
// a worktree. An unknown task yields nil and no error.
func taskTarget(ctx context.Context, get *tasksapp.GetTask, id uuid.UUID) (*terminalmodels.TaskTarget, error) {
	task, err := get.Execute(ctx, tasksmodels.TaskIDFromUUID(id))
	if errors.Is(err, taskserrors.NotFound("")) {
		return nil, nil //nolint:nilnil // The ports define "unknown identifier" as nil and no error.
	}
	if err != nil {
		return nil, fmt.Errorf("find task: %w", err)
	}
	// A task on an irelay node has no worktree on this PC, but it still has a terminal: the node opens it. Its target
	// carries the node, and the terminal module routes the open there.
	if !task.IsRemote() && (!task.Status.HasWorktree() || task.WorktreePath == "") {
		return nil, nil //nolint:nilnil // A task without worktree has no target.
	}
	workspaceID, err := uuid.Parse(task.WorkspaceID)
	if err != nil {
		return nil, nil //nolint:nilnil // A task with an invalid workspace has no target.
	}
	target := &terminalmodels.TaskTarget{WorkspaceID: workspaceID, Name: task.Title, NodeID: task.NodeID}
	if !task.IsRemote() {
		// The worktree of a remote task is on its node, so this PC has no path for it.
		target.Path = task.WorktreePath
	}
	return target, nil
}

// taskRootLookup gives the project_tree module the worktree of a task. It mirrors task_root_resolver in src/app_state.rs.
type taskRootLookup struct {
	get *tasksapp.GetTask
}

var _ projecttreeoutbound.WorkspaceRootLookup = (*taskRootLookup)(nil)

// Find returns the worktree of the task as a root, or nil when the task has none. The root of a task on an irelay node
// names the node and has no path: the tree is read from the node, never from a folder of this PC.
func (l *taskRootLookup) Find(ctx context.Context, id uuid.UUID) (*projecttreemodels.WorkspaceRoot, error) {
	target, err := taskTarget(ctx, l.get, id)
	if err != nil || target == nil {
		return nil, err
	}
	return &projecttreemodels.WorkspaceRoot{Name: target.Name, Path: target.Path, NodeID: target.NodeID}, nil
}

// taskTreeLister reads one folder of the worktree of a task that runs on an irelay node (tasks.ListTaskTree).
type taskTreeLister interface {
	Execute(ctx context.Context, id tasksmodels.TaskID, project string, dir string) ([]tasksmodels.NodeTreeEntry, error)
}

// taskTreeBridge gives the project_tree module the folders of a task that runs on a node. The tasks module reads them
// from the node; project_tree only sees its own tree entries, so it never imports the tasks or the relay modules.
type taskTreeBridge struct {
	list taskTreeLister
}

var _ projecttreeoutbound.RemoteDirectoryReaderPort = (*taskTreeBridge)(nil)

// List lists one folder of the worktree of the task that scope names, on its node. An empty relative is the root.
func (b *taskTreeBridge) List(ctx context.Context, scope projecttreemodels.ProjectScope, relative string) (projecttreemodels.DirectoryContents, error) {
	entries, err := b.list.Execute(ctx, tasksmodels.TaskIDFromUUID(scope.ID()), "", relative)
	if err != nil {
		return projecttreemodels.DirectoryContents{}, err
	}
	contents := projecttreemodels.DirectoryContents{Path: relative, Entries: make([]projecttreemodels.TreeEntry, 0, len(entries))}
	for _, entry := range entries {
		kind := projecttreemodels.TreeEntryFile
		if entry.Directory {
			kind = projecttreemodels.TreeEntryDirectory
		}
		contents.Entries = append(contents.Entries, projecttreemodels.TreeEntry{Name: entry.Name, Path: entry.Path, Kind: kind})
	}
	return contents, nil
}

// taskTargets gives the terminal module the working directory of a task. It mirrors the task lookup of the Rust
// terminal feature.
func taskTargets(get *tasksapp.GetTask) terminalresolver.TaskResolver {
	return func(ctx context.Context, id uuid.UUID) (*terminalmodels.TaskTarget, error) {
		return taskTarget(ctx, get, id)
	}
}

// taskSourceLookup gives the code_hosting module the repository, branch and prompt of a task. It mirrors
// CodeHostTaskSourceBridge in src/app_state.rs: a backlog task has no branch yet, so it has no source.
type taskSourceLookup struct {
	get        *tasksapp.GetTask
	workspaces *workspacesapp.GetWorkspace
	// lifecycle gives the repositories of a multi-project task; without it FindFor only knows the primary one.
	lifecycle *tasksapp.TaskLifecycle
}

var _ codehostingoutbound.TaskSourceLookup = (*taskSourceLookup)(nil)

// Find returns the source of the task, or nil and no error when the task does not exist or is still in backlog.
func (l *taskSourceLookup) Find(ctx context.Context, taskID string) (*codehostingmodels.TaskSource, error) {
	task, found, err := l.loadTask(ctx, taskID)
	if err != nil || !found {
		return nil, err
	}
	return l.primarySource(ctx, task)
}

// FindFor is Find for one repository of a multi-project task. An empty workspaceID, or the primary workspace of the
// task, is Find. For an extra project the source has the path and the base branch of that project and the branch of
// the task; a workspace that is not a project of the task, or an unbound lifecycle, finds nothing. The task is read
// once, and the primary and the extra source are both built from that read.
func (l *taskSourceLookup) FindFor(ctx context.Context, taskID string, workspaceID string) (*codehostingmodels.TaskSource, error) {
	task, found, err := l.loadTask(ctx, taskID)
	if err != nil || !found {
		return nil, err
	}
	primary, err := l.primarySource(ctx, task)
	if err != nil || primary == nil || workspaceID == "" || task.WorkspaceID == workspaceID {
		return primary, err
	}
	if l.lifecycle == nil {
		return nil, nil //nolint:nilnil // Without the lifecycle only the primary repository is known.
	}
	repos, _, err := l.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return nil, fmt.Errorf("task repositories: %w", err)
	}
	for _, repo := range repos {
		if repo.WorkspaceID == workspaceID {
			return taskSource(task, repo.RepoPath, repo.BaseBranch), nil
		}
	}
	return nil, nil //nolint:nilnil // The workspace is not a project of the task.
}

// loadTask reads the task. found is false, with no error, when the identifier is malformed or the task does not exist:
// the port defines both as unknown. Any other failure of the read is returned wrapped.
func (l *taskSourceLookup) loadTask(ctx context.Context, taskID string) (task tasksmodels.Task, found bool, err error) {
	id, err := uuid.Parse(taskID)
	if err != nil {
		return tasksmodels.Task{}, false, nil
	}
	task, err = l.get.Execute(ctx, tasksmodels.TaskIDFromUUID(id))
	if errors.Is(err, taskserrors.NotFound("")) {
		return tasksmodels.Task{}, false, nil
	}
	if err != nil {
		return tasksmodels.Task{}, false, fmt.Errorf("find task: %w", err)
	}
	return task, true, nil
}

// primarySource builds the source of a task from its primary workspace. A backlog task, or a primary workspace that no
// longer exists, has no source: nil and no error.
func (l *taskSourceLookup) primarySource(ctx context.Context, task tasksmodels.Task) (*codehostingmodels.TaskSource, error) {
	if task.Status == tasksmodels.StatusBacklog {
		return nil, nil //nolint:nilnil // A backlog task has no branch yet.
	}
	workspaceID, err := uuid.Parse(task.WorkspaceID)
	if err != nil {
		return nil, fmt.Errorf("task workspace: %w", err)
	}
	workspace, err := findWorkspace(ctx, l.workspaces, workspaceID)
	if err != nil || workspace == nil {
		return nil, err
	}
	return taskSource(task, workspace.Path, task.BaseBranch), nil
}

// taskSource is the source of a task in one repository: its path, the branch of the task and the base branch of that
// repository.
func taskSource(task tasksmodels.Task, repoPath string, baseBranch string) *codehostingmodels.TaskSource {
	return &codehostingmodels.TaskSource{
		RepoPath:    repoPath,
		Branch:      task.Branch,
		BaseBranch:  baseBranch,
		Title:       task.Title,
		Description: task.Prompt,
	}
}

// launchSettings gives the tasks module the launch options of an agent, resolved from the agent settings. It mirrors
// LaunchSettingsBridge in src/app_state.rs.
type launchSettings struct {
	prepareLaunch *agentsettingsapp.PrepareLaunch
}

var _ tasksoutbound.LaunchSettings = (*launchSettings)(nil)

// Prepare returns the launch options for the folder. A failed read or an unknown runtime is an error.
func (l *launchSettings) Prepare(ctx context.Context, cwd string, agent tasksmodels.TaskAgentOptions) (tasksmodels.LaunchOptions, error) {
	overrides := agentsettingsmodels.LaunchOverrides{}
	if agent.Runtime != nil {
		rt, err := agentsettingsmodels.ParseAgentRuntime(agent.Runtime.String())
		if err == nil {
			overrides.Runtime = &rt
		}
	}
	if agent.ModelID != nil && *agent.ModelID != "" {
		provider := ""
		if agent.ModelProvider != nil {
			provider = *agent.ModelProvider
		}
		modelRef := agentsettingsmodels.ModelRef{Provider: provider, Model: *agent.ModelID}
		overrides.Model = &modelRef
	}
	if agent.Thinking != nil && *agent.Thinking != "" {
		thinking, err := agentsettingsmodels.ParseThinkingLevel(*agent.Thinking)
		if err == nil {
			overrides.Thinking = &thinking
		}
	}
	if agent.Profile != nil && *agent.Profile != "" {
		profile, err := agentsettingsmodels.ParseProfileName(*agent.Profile)
		if err == nil {
			overrides.Profile = &profile
		}
	}

	preferences, err := l.prepareLaunch.ExecuteWithOverrides(ctx, cwd, overrides)
	if err != nil {
		return tasksmodels.LaunchOptions{}, fmt.Errorf("prepare launch: %w", err)
	}
	options := tasksmodels.LaunchOptions{
		Limits:         tasksmodels.ResourceLimits{MemoryMB: preferences.MemoryLimitMB, CPUPercent: preferences.CPULimitPercent},
		LimitsDisabled: preferences.LimitsDisabled,
	}
	if preferences.Runtime != nil {
		id, err := tasksmodels.ParseRuntimeID(string(*preferences.Runtime))
		if err != nil {
			return tasksmodels.LaunchOptions{}, fmt.Errorf("prepare launch runtime: %w", err)
		}
		options.Runtime = &id
	}
	if preferences.Model != nil {
		options.Model = &tasksmodels.LaunchModel{Provider: preferences.Model.Provider, Model: preferences.Model.Model}
	}
	if preferences.Thinking != nil {
		thinking := string(*preferences.Thinking)
		options.Thinking = &thinking
	}
	return options, nil
}

// agentCatalogBridge adapts agent_settings to the tasks module's AgentCatalogPort.
type agentCatalogBridge struct {
	getSettings  *agentsettingsapp.GetAgentSettings
	modelCatalog agentsettingsoutbound.ModelCatalogPort
	listProfiles *agentsettingsapp.ListProfiles
	listRuntimes *agentsettingsapp.ListRuntimes
	// resolve picks the agent that runs when none is requested, so the form preselects one that is installed.
	resolve *agentsettingsapp.ResolveRuntime
}

var _ tasksoutbound.AgentCatalogPort = (*agentCatalogBridge)(nil)

func (b *agentCatalogBridge) CatalogForRuntime(ctx context.Context, requested string) (tasksoutbound.AgentCatalogInfo, error) {
	settings, err := b.getSettings.Execute(ctx)
	if err != nil {
		return tasksoutbound.AgentCatalogInfo{}, fmt.Errorf("read agent settings: %w", err)
	}

	installedRuntimes := b.listRuntimes.Execute(ctx)
	runtimeStrings := make([]string, 0, len(installedRuntimes))
	for _, rt := range installedRuntimes {
		runtimeStrings = append(runtimeStrings, string(rt))
	}

	// There is no default agent: the chosen one is the one the user saved, if any.
	chosenRt := ""
	if settings.Runtime != nil {
		chosenRt = string(*settings.Runtime)
		if b.resolve != nil {
			// With no agent installed the saved choice stays: the launch reports the missing agents.
			if resolved, err := b.resolve.Execute(ctx, settings.Runtime); err == nil {
				chosenRt = string(resolved)
			}
		}
	}
	effectiveRtStr := chosenRt
	if requested != "" {
		effectiveRtStr = requested
	}
	parsedRt, err := agentsettingsmodels.ParseAgentRuntime(effectiveRtStr)
	if err != nil {
		parsedRt, err = agentsettingsmodels.ParseAgentRuntime(chosenRt)
		effectiveRtStr = chosenRt
	}
	if err != nil {
		// No agent is chosen and none is requested: nothing to offer but the list of agents.
		return tasksoutbound.AgentCatalogInfo{Runtimes: runtimeStrings}, nil
	}

	// Models
	var modelsList []tasksoutbound.AgentModelOption
	supportsModels := true
	modelsRefs, err := b.modelCatalog.List(ctx, parsedRt)
	// A list still being loaded is the only model failure the form waits for: it polls until the list arrives.
	modelsPending := errors.Is(err, agentsettingserrors.ErrCatalogPending)
	if err == nil {
		for _, m := range modelsRefs {
			modelsList = append(modelsList, tasksoutbound.AgentModelOption{
				Provider: m.Provider,
				Model:    m.Model,
			})
		}
	}
	if len(modelsList) == 0 {
		supportsModels = false
	}

	defaultModel := ""
	if settings.Model != nil && chosenRt == effectiveRtStr {
		defaultModel = settings.Model.Model
	}

	// Thinking levels
	supportedThinking := agentsettingsmodels.SupportedBy(parsedRt)
	thinkingStrings := make([]string, 0, len(supportedThinking))
	for _, th := range supportedThinking {
		thinkingStrings = append(thinkingStrings, string(th))
	}
	supportsThinking := len(thinkingStrings) > 0

	defaultThinking := ""
	if settings.Thinking != nil && supportsThinking {
		if settings.Thinking.IsSupportedBy(parsedRt) {
			defaultThinking = string(*settings.Thinking)
		}
	}

	// Profiles: only runtimes supporting Gentle AI profiles (gentle-shell and pi)
	supportsProfiles := parsedRt.SupportsProfiles()
	var profilesList []string
	activeProfile := ""
	defaultProfile := ""
	if supportsProfiles {
		cat, err := b.listProfiles.Execute(ctx)
		if err == nil {
			profilesList = cat.Names
			if cat.Active != nil {
				activeProfile = *cat.Active
			}
		}
		if len(profilesList) == 0 {
			supportsProfiles = false
		}
		if settings.Profile != nil {
			defaultProfile = settings.Profile.String()
		} else if activeProfile != "" {
			defaultProfile = activeProfile
		}
	}

	return tasksoutbound.AgentCatalogInfo{
		ChosenRuntime:    chosenRt,
		Runtimes:         runtimeStrings,
		SelectedRuntime:  effectiveRtStr,
		SupportsModels:   supportsModels,
		ModelsPending:    modelsPending,
		Models:           modelsList,
		DefaultModel:     defaultModel,
		SupportsThinking: supportsThinking,
		ThinkingLevels:   thinkingStrings,
		DefaultThinking:  defaultThinking,
		SupportsProfiles: supportsProfiles,
		Profiles:         profilesList,
		ActiveProfile:    activeProfile,
		DefaultProfile:   defaultProfile,
	}, nil
}

// remoteMergeBridge adapts the code_hosting remote merge to the port the tasks module consumes. The two modules name
// the outcome differently, so the composition root maps it, as the Rust CodeHostRemoteMergeBridge does.
type remoteMergeBridge struct {
	inner codehostinginbound.RemoteMergePort
}

var _ tasksoutbound.RemoteMerge = (*remoteMergeBridge)(nil)

// MergeOpenRequest merges the open merge request of the task and maps the outcome to the tasks names.
func (b *remoteMergeBridge) MergeOpenRequest(ctx context.Context, taskID string) (tasksoutbound.RemoteMergeOutcome, error) {
	outcome, err := b.inner.MergeOpenRequest(ctx, taskID)
	return mapRemoteMergeOutcome(outcome, err)
}

// PreviewMergeOpenRequestFor reports, without merging, the outcome MergeOpenRequestFor would have.
func (b *remoteMergeBridge) PreviewMergeOpenRequestFor(ctx context.Context, taskID string, workspaceID string) (tasksoutbound.RemoteMergeOutcome, error) {
	outcome, err := b.inner.PreviewMergeOpenRequestFor(ctx, taskID, workspaceID)
	return mapRemoteMergeOutcome(outcome, err)
}

// MergeOpenRequestFor merges the open merge request of one repository of a multi-project task.
func (b *remoteMergeBridge) MergeOpenRequestFor(ctx context.Context, taskID string, workspaceID string) (tasksoutbound.RemoteMergeOutcome, error) {
	outcome, err := b.inner.MergeOpenRequestFor(ctx, taskID, workspaceID)
	return mapRemoteMergeOutcome(outcome, err)
}

// PreviewMergeOpenRequest reports, without merging, the outcome MergeOpenRequest would have.
func (b *remoteMergeBridge) PreviewMergeOpenRequest(ctx context.Context, taskID string) (tasksoutbound.RemoteMergeOutcome, error) {
	outcome, err := b.inner.PreviewMergeOpenRequest(ctx, taskID)
	return mapRemoteMergeOutcome(outcome, err)
}

// mapRemoteMergeOutcome maps a code_hosting outcome to the tasks names.
func mapRemoteMergeOutcome(outcome codehostinginbound.RemoteMergeOutcome, err error) (tasksoutbound.RemoteMergeOutcome, error) {
	if err != nil {
		return 0, err
	}
	switch outcome {
	case codehostinginbound.RemoteMergeMerged:
		return tasksoutbound.RemoteMerged, nil
	case codehostinginbound.RemoteMergeNoOpenRequest:
		return tasksoutbound.RemoteNoOpenRequest, nil
	case codehostinginbound.RemoteMergeAlreadyMerged:
		return tasksoutbound.RemoteAlreadyMerged, nil
	case codehostinginbound.RemoteMergeBranchDiffers:
		return tasksoutbound.RemoteBranchDiffers, nil
	default:
		return 0, fmt.Errorf("unknown remote merge outcome %d", outcome)
	}
}

// taskFileSearch gives the composer of the tasks module the file search of the project tree for the @ completion.
// The project tree is built after the tasks module, so the search is bound once it exists (see New).
type taskFileSearch struct {
	search *projecttreeapp.SearchProjectFiles
	tasks  *tasksapp.GetTask
}

// Files lists the files of the worktree of the task whose path matches the query. When the task is still in
// backlog (no worktree), it falls back to the files of its workspace. It finds nothing while unbound.
func (b *taskFileSearch) Files(ctx context.Context, id tasksmodels.TaskID, query string) ([]string, error) {
	if b.search == nil {
		return nil, nil
	}
	files, err := b.search.Execute(ctx, projecttreemodels.TaskScope(id.UUID()), query)
	if err == nil {
		return files, nil
	}
	if b.tasks != nil {
		task, taskErr := b.tasks.Execute(ctx, id)
		if taskErr == nil && task.WorkspaceID != "" {
			if wsUUID, parseErr := uuid.Parse(task.WorkspaceID); parseErr == nil {
				return b.search.Execute(ctx, projecttreemodels.WorkspaceScope(wsUUID), query)
			}
		}
	}
	return nil, err
}

// WorkspaceFiles lists the project files of a workspace whose path matches the query.
func (b *taskFileSearch) WorkspaceFiles(ctx context.Context, workspaceID string, query string) ([]string, error) {
	if b.search == nil || workspaceID == "" {
		return nil, nil
	}
	wsUUID, err := uuid.Parse(workspaceID)
	if err != nil {
		return nil, nil
	}
	return b.search.Execute(ctx, projecttreemodels.WorkspaceScope(wsUUID), query)
}

type projectTreePanels interface {
	RenderTree(ctx context.Context, rawScope string) templ.Component
	TreePanel(ctx context.Context, rawScope string) templ.Component
	ChangesPanel(ctx context.Context, rawScope string) templ.Component
	RenderFile(ctx context.Context, rawScope string, file string) templ.Component
}

// taskPanels gives the Files and Changes tabs of a task the project views of the project tree, and the PR/MR tab
// the merge request panel of code hosting. The PR/MR tab shows one titled panel per repository of a multi-project task;
// the lookups below are bound after the tasks and workspaces modules exist (see New).
type taskPanels struct {
	inner projectTreePanels
	// get, lifecycle and workspaces read the repositories of a task. Without them, or when they fail, the tab shows the
	// single panel of the primary repository.
	get        *tasksapp.GetTask
	lifecycle  *tasksapp.TaskLifecycle
	workspaces *workspacesapp.GetWorkspace
}

var _ tasksinbound.ProjectPanels = (*taskPanels)(nil)

// RenderTree is the project root page of a scope.
func (b *taskPanels) RenderTree(ctx context.Context, rawScope string) templ.Component {
	return b.inner.RenderTree(ctx, rawScope)
}

// TreePanel is the tree of a scope without its page.
func (b *taskPanels) TreePanel(ctx context.Context, rawScope string) templ.Component {
	return b.inner.TreePanel(ctx, rawScope)
}

// ChangesPanel is the changes panel of a scope.
func (b *taskPanels) ChangesPanel(ctx context.Context, rawScope string) templ.Component {
	return b.inner.ChangesPanel(ctx, rawScope)
}

// RenderFile is the editor of one file of a scope.
func (b *taskPanels) RenderFile(ctx context.Context, rawScope string, file string) templ.Component {
	return b.inner.RenderFile(ctx, rawScope, file)
}

// MergeRequestPanel is the merge/pull request panel of a task. A single-project task has the one panel of its primary
// repository; a multi-project task has one block per repository, primary first, each titled with its project.
func (b *taskPanels) MergeRequestPanel(ctx context.Context, taskID string) templ.Component {
	projects := b.mergeRequestProjects(ctx, taskID)
	if projects == nil {
		return codehostingcomponents.TaskMergeRequestPanel(codehostingcomponents.TaskMergeRequestPanelProps{
			TaskID: taskID,
		})
	}
	return codehostingcomponents.TaskMergeRequestProjects(codehostingcomponents.TaskMergeRequestProjectsProps{
		TaskID:   taskID,
		Projects: projects,
	})
}

// mergeRequestProjects names the repositories of a multi-project task, primary first, for the PR/MR tab. It returns nil
// when the task is single-project, when the lookups are unbound, or when the repositories cannot be read: the tab then
// keeps its single panel. A failed read is logged, never returned, so it never fails the tab.
func (b *taskPanels) mergeRequestProjects(ctx context.Context, taskID string) []codehostingcomponents.TaskMergeRequestProjectProps {
	if b.get == nil || b.lifecycle == nil {
		return nil
	}
	id, err := uuid.Parse(taskID)
	if err != nil {
		return nil
	}
	task, err := b.get.Execute(ctx, tasksmodels.TaskIDFromUUID(id))
	if errors.Is(err, taskserrors.NotFound("")) {
		return nil
	}
	if err != nil {
		slog.WarnContext(ctx, "cannot read the task of the merge request tab", "task", taskID, "error", err)
		return nil
	}
	repos, multi, err := b.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		slog.WarnContext(ctx, "cannot read the repositories of the merge request tab", "task", taskID, "error", err)
		return nil
	}
	if !multi {
		return nil
	}
	projects := make([]codehostingcomponents.TaskMergeRequestProjectProps, 0, len(repos))
	for _, repo := range repos {
		projectID := repo.WorkspaceID
		if projectID == task.WorkspaceID {
			projectID = ""
		}
		projects = append(projects, codehostingcomponents.TaskMergeRequestProjectProps{
			Name:        b.projectName(ctx, repo),
			WorkspaceID: projectID,
		})
	}
	return projects
}

// projectName is the heading of a repository of a task: its workspace name, or the folder of its worktree when the
// workspace cannot be read. A failed read is logged and the folder names the project instead.
func (b *taskPanels) projectName(ctx context.Context, repo tasksapp.TaskRepo) string {
	if b.workspaces != nil {
		if id, err := uuid.Parse(repo.WorkspaceID); err == nil {
			workspace, err := findWorkspace(ctx, b.workspaces, id)
			if err != nil {
				slog.WarnContext(ctx, "cannot read the workspace of a repository of the merge request tab", "workspace", repo.WorkspaceID, "error", err)
			} else if workspace != nil && workspace.Name != "" {
				return workspace.Name
			}
		}
	}
	return repo.Folder()
}

// jiraTaskCreation adapts tasks.Create to jira's outbound.TaskCreation interface.
type jiraTaskCreation struct {
	create *tasksapp.CreateTask
}

var _ jiraoutbound.TaskCreation = (*jiraTaskCreation)(nil)

func (b *jiraTaskCreation) Create(ctx context.Context, input jiraoutbound.NewLinkedTask) (jiraoutbound.CreatedLinkedTask, error) {
	priority := tasksmodels.PriorityNormal
	switch input.Priority {
	case jiramodels.PriorityHintLow:
		priority = tasksmodels.PriorityLow
	case jiramodels.PriorityHintHigh:
		priority = tasksmodels.PriorityHigh
	case jiramodels.PriorityHintUrgent:
		priority = tasksmodels.PriorityUrgent
	}
	out, err := b.create.Execute(ctx, tasksmodels.NewTask{
		WorkspaceID:       input.WorkspaceID,
		BaseBranch:        input.BaseBranch,
		Title:             input.Title,
		Prompt:            input.Prompt,
		Priority:          priority,
		StartNow:          input.StartNow,
		RelatedProjectIDs: input.RelatedProjectIDs,
		Projects:          jiraConversionProjects(input.Projects),
	})
	if err != nil {
		return jiraoutbound.CreatedLinkedTask{}, err
	}
	var startErr *string
	if out.StartError != nil {
		s := out.StartError.Error()
		startErr = &s
	}
	return jiraoutbound.CreatedLinkedTask{
		TaskID:     out.Task.ID.String(),
		StartError: startErr,
	}, nil
}

// jiraConversionProjects maps the editable projects of a converted issue to the tasks module's projects, in order.
func jiraConversionProjects(projects []jiraoutbound.NewLinkedProject) []tasksmodels.TaskProject {
	var mapped []tasksmodels.TaskProject
	for _, project := range projects {
		mapped = append(mapped, tasksmodels.TaskProject{WorkspaceID: project.WorkspaceID, BaseBranch: project.BaseBranch})
	}
	return mapped
}

// jiraWorkspaceCatalog adapts workspaces to jira's outbound.WorkspaceCatalog interface.
type jiraWorkspaceCatalog struct {
	list     *workspacesapp.ListWorkspaces
	branches *tasksapp.ListWorkspaceBranches
}

var _ jiraoutbound.WorkspaceCatalog = (*jiraWorkspaceCatalog)(nil)

func (b *jiraWorkspaceCatalog) Workspaces(ctx context.Context) ([]jiramodels.WorkspaceOption, error) {
	wsList, err := b.list.Execute(ctx)
	if err != nil {
		return nil, err
	}
	opts := make([]jiramodels.WorkspaceOption, 0, len(wsList))
	for _, ws := range wsList {
		opts = append(opts, jiramodels.WorkspaceOption{
			ID:         ws.ID.String(),
			Name:       ws.Name,
			BaseBranch: ws.BaseBranch,
			Path:       ws.Path,
		})
	}
	return opts, nil
}

// Branches lists the local and remote branches of the workspace repository, as the task forms do.
func (b *jiraWorkspaceCatalog) Branches(ctx context.Context, workspaceID string) ([]jiramodels.BranchOption, error) {
	listed, err := b.branches.Execute(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	opts := make([]jiramodels.BranchOption, 0, len(listed))
	for _, branch := range listed {
		opts = append(opts, jiramodels.BranchOption{Name: branch.Name, Remote: branch.Remote})
	}
	return opts, nil
}

// openWithWorktrees gives the open_with module the worktree of a task and its editable projects.
type openWithWorktrees struct {
	get        *tasksapp.GetTask
	lifecycle  *tasksapp.TaskLifecycle
	workspaces *workspacesapp.GetWorkspace
}

var _ openwithoutbound.WorktreeLookup = (*openWithWorktrees)(nil)

// Path returns the worktree directory, or errors.ErrWorktreeNotFound when the task has none.
func (l *openWithWorktrees) Path(ctx context.Context, taskID string) (string, error) {
	id, err := uuid.Parse(taskID)
	if err != nil {
		return "", openwitherrors.ErrWorktreeNotFound
	}
	target, err := taskTarget(ctx, l.get, id)
	if err != nil {
		return "", err
	}
	if target == nil {
		return "", openwitherrors.ErrWorktreeNotFound
	}
	return target.Path, nil
}

// Projects lists the editable projects of the task: its primary repository and its extra projects, in the order of the
// task repositories. Each is labelled with its workspace name. A read-only related project is not one of them, and a
// task without worktree has none.
func (l *openWithWorktrees) Projects(ctx context.Context, taskID string) ([]openwithmodels.Project, error) {
	id, err := uuid.Parse(taskID)
	if err != nil {
		return nil, openwitherrors.ErrWorktreeNotFound
	}
	task, err := l.get.Execute(ctx, tasksmodels.TaskIDFromUUID(id))
	if errors.Is(err, taskserrors.NotFound("")) {
		return nil, openwitherrors.ErrWorktreeNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find task: %w", err)
	}
	if !task.Status.HasWorktree() || task.WorktreePath == "" {
		return nil, openwitherrors.ErrWorktreeNotFound
	}
	repos, _, err := l.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return nil, fmt.Errorf("task repositories: %w", err)
	}
	projects := make([]openwithmodels.Project, 0, len(repos))
	for _, repo := range repos {
		projects = append(projects, openwithmodels.Project{ID: repo.WorkspaceID, Label: l.projectLabel(ctx, repo), Path: repo.WorktreePath})
	}
	return projects, nil
}

// projectLabel names an editable project after its workspace, or after the folder of its worktree when the workspace
// cannot be read. A failed read is logged, never returned, so one unreadable workspace does not hide the others.
func (l *openWithWorktrees) projectLabel(ctx context.Context, repo tasksapp.TaskRepo) string {
	if id, err := uuid.Parse(repo.WorkspaceID); err == nil {
		workspace, err := findWorkspace(ctx, l.workspaces, id)
		if err != nil {
			slog.WarnContext(ctx, "cannot read the workspace of a project of the open with dialog", "workspace", repo.WorkspaceID, "error", err)
		} else if workspace != nil && workspace.Name != "" {
			return workspace.Name
		}
	}
	return repo.Folder()
}

// settingsNotifier turns "the agent settings changed" into the notice that every open page receives
// on its live stream, so each page refreshes its agent bar.
type settingsNotifier struct{ hub *notify.Hub }

// SettingsChanged publishes the notice.
func (n settingsNotifier) SettingsChanged() {
	n.hub.Publish(agentsettingscomponents.SettingsChangedNotice)
}

// executablePicker gives the preferences module the native file dialog of the open_with module. The
// dialog is wired after both modules exist, because the preferences module is built first.
type executablePicker struct {
	pick func(ctx context.Context) (string, error)
}

// Pick shows the dialog; a machine without one is reported with the preferences error.
func (p *executablePicker) Pick(ctx context.Context) (string, error) {
	path, err := p.pick(ctx)
	if errors.Is(err, openwitherrors.ErrNativePickerUnavailable) {
		return "", prefserrors.ErrPickerUnavailable
	}
	if err != nil {
		return "", fmt.Errorf("pick the shell: %w", err)
	}
	return path, nil
}

// terminalShellSource reads the shell chosen in the settings for each new terminal. A failed read
// is logged and the platform default applies, so a damaged setting never blocks the terminal.
func terminalShellSource(get *prefsapp.GetTerminalShell, logger *slog.Logger) func(ctx context.Context) string {
	return func(ctx context.Context) string {
		shell, err := get.Execute(ctx)
		if err != nil {
			logger.Warn("cannot read the terminal shell; using the default", "error", err)
			return ""
		}
		return shell.Path()
	}
}

// jiraTaskPanels is the Jira panel of the jira module as the detail page of a task reads it.
type jiraTaskPanels interface {
	TaskPanel(ctx context.Context, taskID string) (bool, templ.Component)
}

// taskJiraPanel gives the detail page of a task its Jira tab. The jira module is built after the tasks module, so the
// panel is bound once the jira module exists; before that the tab is not offered.
type taskJiraPanel struct {
	inner jiraTaskPanels
}

var _ tasksinbound.JiraPanels = (*taskJiraPanel)(nil)

// Panel tells whether the Jira tab of a task is offered and gives its panel.
func (b *taskJiraPanel) Panel(ctx context.Context, taskID string) (bool, templ.Component) {
	if b.inner == nil {
		return false, nil
	}
	return b.inner.TaskPanel(ctx, taskID)
}

// jiraIssueReleaser frees the Jira issue of a task.
type jiraIssueReleaser interface {
	Execute(ctx context.Context, taskID string) error
}

// discardReleaseAttempts is how many times the release of the Jira issue of a discarded task is tried.
const discardReleaseAttempts = 3

// taskDiscardJiraRelease frees the Jira issue of a discarded task so a new task can be created from it. The jira module
// is built after the tasks module, so it is bound afterwards; before that nothing is released. A failure is logged: the
// task is already discarded and the discard must not fail for it.
type taskDiscardJiraRelease struct {
	inner  jiraIssueReleaser
	logger *slog.Logger
}

var _ tasksoutbound.DiscardListener = (*taskDiscardJiraRelease)(nil)

// Discarded releases the issue linked to the task.
func (b *taskDiscardJiraRelease) Discarded(ctx context.Context, id tasksmodels.TaskID) {
	if b.inner == nil {
		return
	}
	// The discard is already recorded, so a transient failure is retried a few times: nothing else would free the issue.
	var err error
	for range discardReleaseAttempts {
		if err = b.inner.Execute(ctx, id.String()); err == nil {
			return
		}
	}
	b.logger.WarnContext(ctx, "release the jira issue of a discarded task", "task", id.String(), "attempts", discardReleaseAttempts, "error", err)
}

// jiraTaskLinker attaches a web link to the Jira issue of a task; the jira AddTaskLink use case satisfies it.
type jiraTaskLinker interface {
	Execute(ctx context.Context, taskID string, url string, title string) (bool, error)
}

// mergedRequestJiraLink links the merge or pull request a task just merged to the Jira issue of that task. The jira
// module is built after code_hosting, so it is bound afterwards; before that nothing is linked.
type mergedRequestJiraLink struct {
	inner jiraTaskLinker
	// multiProject tells whether the task has several projects, so the link names the project of the request. Unbound,
	// or when it fails, the title keeps the single-project form and the failure is logged.
	multiProject func(ctx context.Context, taskID string) (bool, error)
	logger       *slog.Logger
	// retryPause overrides mergedLinkPause (tests).
	retryPause time.Duration
}

var _ codehostingoutbound.MergedRequestObserver = (*mergedRequestJiraLink)(nil)

// MergeRequestMerged adds the request as a link of the issue of the task. A task without issue, or without Jira
// connection, is skipped silently: only a real Jira failure is returned (and logged by the caller).
func (b *mergedRequestJiraLink) MergeRequestMerged(ctx context.Context, taskID string, provider codehostingmodels.HostingProvider, project string, request codehostingmodels.MergeRequest) error {
	if b.inner == nil {
		return nil
	}
	title := mergeRequestLinkTitle(provider, project, request, b.hasSeveralProjects(ctx, taskID))
	var err error
	// Adding the same URL again only updates the link, so a transient failure is simply tried again, within the
	// deadline of ctx. A permanent one (rejected token, missing issue) is returned at once: repeating it changes nothing.
	for attempt := 1; attempt <= mergedLinkAttempts; attempt++ {
		_, err = b.inner.Execute(ctx, taskID, request.WebURL, title)
		if err == nil || errors.Is(err, jiraerrors.NotConfigured()) {
			return nil
		}
		if !jiraerrors.IsTransient(err) || attempt == mergedLinkAttempts {
			return err
		}
		if ctx.Err() != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Duration(attempt) * b.pause()):
		}
	}
	return err
}

// hasSeveralProjects tells whether the task has more than one project, which is when the link title must name the project
// of the request. Without the check, or when it fails, the answer is no: the title keeps the single-project form.
func (b *mergedRequestJiraLink) hasSeveralProjects(ctx context.Context, taskID string) bool {
	if b.multiProject == nil {
		b.log().WarnContext(ctx, "the project check of the merged request link is not bound; the link title names no project", "task_id", taskID)
		return false
	}
	multi, err := b.multiProject(ctx, taskID)
	if err != nil {
		b.log().WarnContext(ctx, "cannot tell whether the task has several projects; the link title names no project", "task_id", taskID, "error", err)
		return false
	}
	return multi
}

// log is the logger of the bridge, the default one unless it was given.
func (b *mergedRequestJiraLink) log() *slog.Logger {
	if b.logger != nil {
		return b.logger
	}
	return slog.Default()
}

// pause is the wait before the next attempt, multiplied by the attempt number.
func (b *mergedRequestJiraLink) pause() time.Duration {
	if b.retryPause > 0 {
		return b.retryPause
	}
	return mergedLinkPause
}

// mergedLinkPause is the base wait between two attempts of adding the link.
const mergedLinkPause = 400 * time.Millisecond

// mergedLinkAttempts is how many times adding the link of a merged request to Jira is tried.
const mergedLinkAttempts = 3

// taskSeveralProjects is the check of the merged request link: whether the task has more than one repository, read through
// the lifecycle of the tasks module that knows the repositories of a task.
func taskSeveralProjects(get *tasksapp.GetTask, lifecycle *tasksapp.TaskLifecycle) func(ctx context.Context, taskID string) (bool, error) {
	return func(ctx context.Context, taskID string) (bool, error) {
		id, err := uuid.Parse(taskID)
		if err != nil {
			return false, fmt.Errorf("parsing the task id %q: %w", taskID, err)
		}
		task, err := get.Execute(ctx, tasksmodels.TaskIDFromUUID(id))
		if err != nil {
			return false, fmt.Errorf("reading the task %q: %w", taskID, err)
		}
		repos, _, err := lifecycle.TaskRepos(ctx, task)
		if err != nil {
			return false, fmt.Errorf("reading the repositories of the task %q: %w", taskID, err)
		}
		return len(repos) > 1, nil
	}
}

// mergeRequestLinkTitle names the link like the provider does: `MR !7: title` on GitLab, `PR #7: title` on GitHub. When
// the task has several projects the label names the project of the request too: `MR !7 (acme/api): title`, and
// `PR #7 (owner/repo): title` on GitHub, so the same IID of two projects can be told apart.
func mergeRequestLinkTitle(provider codehostingmodels.HostingProvider, project string, request codehostingmodels.MergeRequest, withProject bool) string {
	label := fmt.Sprintf("MR !%d", request.IID)
	if provider == codehostingmodels.GitHub {
		label = fmt.Sprintf("PR #%d", request.IID)
	}
	if withProject && project != "" {
		label += " (" + project + ")"
	}
	if title := strings.TrimSpace(request.Title); title != "" {
		return label + ": " + title
	}
	return label
}

// jiraTaskInfo adapts the tasks use cases to the TaskInfo port of the jira module: the title and the state of a task,
// its agent working time and its commits.
type jiraTaskInfo struct {
	get     *tasksapp.GetTask
	runTime *tasksapp.GetTaskRunTime
	diff    *tasksapp.GetTaskCommittedDiff
}

var _ jiraoutbound.TaskInfo = (*jiraTaskInfo)(nil)

// Info reads the task a worklog is proposed from. The commits are optional: a branch that cannot be read yet leaves
// the description to the title alone, and the failure is logged.
func (b *jiraTaskInfo) Info(ctx context.Context, taskID string) (jiraoutbound.TaskSnapshot, error) {
	id, err := tasksmodels.ParseTaskID(taskID)
	if err != nil {
		return jiraoutbound.TaskSnapshot{}, err
	}
	task, err := b.get.Execute(ctx, id)
	if err != nil {
		return jiraoutbound.TaskSnapshot{}, err
	}
	runTime, err := b.runTime.Execute(ctx, id)
	if err != nil {
		return jiraoutbound.TaskSnapshot{}, err
	}
	var commits []string
	diff, err := b.diff.Execute(ctx, id)
	if err != nil {
		slog.WarnContext(ctx, "cannot read the commits of a task for its worklog", "task", taskID, "error", err)
	} else {
		commits = diff.Commits
	}
	return jiraoutbound.TaskSnapshot{
		Title:        task.Title,
		Finished:     jiraTaskFinished(task.Status),
		AgentRunTime: runTime,
		Commits:      commits,
	}, nil
}

// jiraTaskFinished tells whether a task has ended its work, so its worklog is offered: its changes wait for review or
// are already merged.
func jiraTaskFinished(status tasksmodels.TaskStatus) bool {
	return status == tasksmodels.StatusAwaitingReview || status == tasksmodels.StatusMerged
}

// layoutSource arranges the workspaces of the sidebar into pinned, grouped and ungrouped. The workspace_groups
// use case satisfies it; the bridge depends on the interface so it can be tested without a database.
type layoutSource interface {
	Execute(ctx context.Context, workspaceIDs []string) (wgmodels.Layout, error)
}

// sidebarArranger presents the workspace_groups module as the sidebar arranger of the tasks module. The
// tasks module never imports the groups module: the layout is mapped to the tasks layout types here.
type sidebarArranger struct {
	layouts layoutSource
}

var _ tasksoutbound.SidebarArranger = (*sidebarArranger)(nil)

// Arrange returns the layout of the given workspace ids, in the tasks layout types.
func (a *sidebarArranger) Arrange(ctx context.Context, workspaceIDs []string) (tasksmodels.SidebarLayout, error) {
	layout, err := a.layouts.Execute(ctx, workspaceIDs)
	if err != nil {
		return tasksmodels.SidebarLayout{}, fmt.Errorf("arrange the sidebar workspaces: %w", err)
	}
	out := tasksmodels.SidebarLayout{
		Pinned:    layout.Pinned,
		Groups:    make([]tasksmodels.LayoutGroup, 0, len(layout.Groups)),
		Ungrouped: layout.Ungrouped,
	}
	for _, members := range layout.Groups {
		out.Groups = append(out.Groups, tasksmodels.LayoutGroup{
			ID:         members.Group.ID(),
			Name:       members.Group.Name(),
			Color:      members.Group.Color(),
			Collapsed:  members.Group.Collapsed(),
			Workspaces: members.Workspaces,
		})
	}
	return out, nil
}

// workspaceGroupCatalog lists the workspaces the group management card assigns. The workspace_groups module never
// imports the workspaces module: the composition root maps its workspaces here.
type workspaceGroupCatalog struct {
	list *workspacesapp.ListWorkspaces
}

var _ wginbound.WorkspaceCatalog = (*workspaceGroupCatalog)(nil)

// List returns every workspace by name, with its palette color ("" when it has none).
func (c *workspaceGroupCatalog) List(ctx context.Context) ([]wginbound.WorkspaceInfo, error) {
	workspaces, err := c.list.Execute(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the workspaces to group: %w", err)
	}
	out := make([]wginbound.WorkspaceInfo, 0, len(workspaces))
	for _, workspace := range workspaces {
		out = append(out, wginbound.WorkspaceInfo{ID: workspace.ID.String(), Name: workspace.Name, Color: derefColor(workspace.Color)})
	}
	return out, nil
}

// workspaceGroupDirectory tells the workspaces screens which group each workspace is in. The workspaces module never
// imports the workspace_groups module: the composition root maps its assignments here. It is bound once both modules
// exist; before that nothing is grouped.
type workspaceGroupDirectory struct {
	assigned *wgapp.ListAssignments
	list     *workspacesapp.ListWorkspaces
	move     *wgapp.MoveWorkspace
}

var _ workspacesinbound.GroupDirectory = (*workspaceGroupDirectory)(nil)

// Directory returns every group in order and the group id of each grouped workspace.
func (d *workspaceGroupDirectory) Directory(ctx context.Context) ([]workspacesinbound.GroupInfo, map[string]string, error) {
	if d.assigned == nil || d.list == nil {
		return nil, nil, nil
	}
	workspaces, err := d.list.Execute(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list the workspaces to place in groups: %w", err)
	}
	ids := make([]string, 0, len(workspaces))
	for _, workspace := range workspaces {
		ids = append(ids, workspace.ID.String())
	}
	assigned, err := d.assigned.Execute(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("list the groups of the workspaces: %w", err)
	}
	groups := make([]workspacesinbound.GroupInfo, 0, len(assigned.Groups))
	groupOf := make(map[string]string, len(ids))
	for _, members := range assigned.Groups {
		groups = append(groups, workspacesinbound.GroupInfo{ID: members.Group.ID(), Name: members.Group.Name(), Color: members.Group.Color()})
		for _, id := range members.Workspaces {
			groupOf[id] = members.Group.ID()
		}
	}
	return groups, groupOf, nil
}

// Assign puts a workspace in a group. Before the groups module is bound it does nothing, like the directory.
func (d *workspaceGroupDirectory) Assign(ctx context.Context, workspaceID string, groupID string) error {
	if d.move == nil {
		return nil
	}
	if err := d.move.Execute(ctx, workspaceID, groupID); err != nil {
		return fmt.Errorf("put the workspace in its group: %w", err)
	}
	return nil
}

// installedRuntimeResolver adapts the agent settings use case to the tasks module: the identifier of the agent a launch asks
// for goes in, the identifier of the one that will run comes out. An identifier it does not know is left as it is, so
// the router reports it as unknown instead of hiding it behind another agent.
func installedRuntimeResolver(resolve *agentsettingsapp.ResolveRuntime) func(context.Context, string) (string, error) {
	return func(ctx context.Context, requested string) (string, error) {
		if requested == "" {
			// No agent is requested and there is no default: the use case explains that one has to be chosen.
			_, err := resolve.Execute(ctx, nil)
			return "", err //nolint:wrapcheck // the message is user-visible and names how to fix it; passed unchanged
		}
		parsed, err := agentsettingsmodels.ParseAgentRuntime(requested)
		if err != nil {
			return requested, nil //nolint:nilerr // an unknown identifier is reported by the router, not replaced
		}
		resolved, err := resolve.Execute(ctx, &parsed)
		if err != nil {
			return "", err //nolint:wrapcheck // the message is user-visible and names how to fix it; passed unchanged
		}
		return string(resolved), nil
	}
}

// nodeAgentTerminal runs the TUI agents of the tasks that run on an irelay node. The agent runs in a terminal session of the
// node, which the bridge registers for the task, so the task shows it as a local agent's session and its exit reaches the
// task the same way. It implements the tasks port NodeAgentTerminal, so the tasks module never imports the terminal module.
// Like the bridge, it is built before the terminal module and attached to the remote terminal adapter once that exists.
type nodeAgentTerminal struct {
	bridge *terminalAgentBridge

	// mu guards remote, which is set by attach.
	mu     sync.Mutex
	remote terminaloutbound.RemoteTerminals
}

var _ tasksoutbound.NodeAgentTerminal = (*nodeAgentTerminal)(nil)

// newDetachedNodeAgentTerminal builds the node agent terminal over the bridge, before the terminal module exists.
func newDetachedNodeAgentTerminal(bridge *terminalAgentBridge) *nodeAgentTerminal {
	return &nodeAgentTerminal{bridge: bridge}
}

// attach connects the node agent terminal to the remote terminal adapter of the terminal module.
func (n *nodeAgentTerminal) attach(remote terminaloutbound.RemoteTerminals) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.remote = remote
}

// SpawnOnNode opens the agent program on the node of the task, in the task folder there, and registers its session for the
// task. The folder comes from the terminal target of the task, which is the node folder of its worktree. A task without a
// node or a folder on it is refused, and so is a node that refuses the program, with the node's reason.
func (n *nodeAgentTerminal) SpawnOnNode(ctx context.Context, taskID tasksmodels.TaskID, program tasksoutbound.NodeProgram) (string, error) {
	n.mu.Lock()
	remote := n.remote
	n.mu.Unlock()
	if remote == nil {
		return "", errTerminalNotReady
	}
	pty, resolve, err := n.bridge.ready()
	if err != nil {
		return "", err
	}
	target, err := resolve(ctx, taskID.UUID())
	if err != nil {
		return "", err //nolint:wrapcheck // the resolver returns the domain errors of the terminal module, shown as they are
	}
	if target == nil || target.NodeID == "" || target.NodePath == "" {
		return "", errors.New("la tarea no tiene carpeta en su nodo")
	}
	bridge := n.bridge
	bridge.mu.Lock()
	bridge.spawning++
	bridge.mu.Unlock()
	session, err := remote.OpenProgram(ctx, *target, terminalAgentSize, terminalmodels.NodeProgram{
		Name: program.Name,
		Args: append([]string(nil), program.Args...),
		Hook: program.Hook,
	})

	bridge.mu.Lock()
	bridge.spawning--
	if err != nil {
		bridge.releaseEarlyLocked()
		bridge.mu.Unlock()
		return "", fmt.Errorf("el agente no arrancó en su nodo: %w", err)
	}
	// The registration mirrors the one of a local spawn: the session of the task is the new one, and an exit that came
	// before the open returned is delivered now.
	previous, hadPrevious := bridge.sessions[taskID]
	if hadPrevious {
		delete(bridge.tasks, previous)
	}
	bridge.sessions[taskID] = session.ID
	bridge.tasks[session.ID] = taskID
	exitCode, exited := bridge.early[session.ID]
	delete(bridge.early, session.ID)
	bridge.releaseEarlyLocked()
	handler := bridge.handler
	bridge.mu.Unlock()

	if hadPrevious {
		if closeErr := pty.Close(context.WithoutCancel(ctx), previous); closeErr != nil && !errors.Is(closeErr, terminalerrors.ErrSessionNotFound) {
			slog.Warn("could not close the replaced terminal session", "task", taskID.String(), "error", closeErr)
		}
	}
	if exited && handler != nil {
		handler(taskID, exitCode)
	}
	return session.ID.String(), nil
}

// nodeWorktreeTasks loads a task: the node that holds its worktree and the worktree on this PC, which names the folder on
// the node.
type nodeWorktreeTasks interface {
	Execute(ctx context.Context, id tasksmodels.TaskID) (tasksmodels.Task, error)
}

// nodeReadTimeout bounds one read of a node worktree, so a stalled node never holds a file view.
const nodeReadTimeout time.Duration = 60 * time.Second

// nodeWorktreeBridge gives the project_tree module the files, the changes and the search of a task worktree that lives on
// an irelay node. It dials the node over the pinned mutual TLS channel with the identity of this PC and sends the worktree
// as its workspace-relative folder. The project_tree module never imports the tasks, terminal or relay modules: this
// bridge is the only place they meet.
type nodeWorktreeBridge struct {
	tasks        nodeWorktreeTasks
	endpoints    terminaloutbound.NodeEndpoints
	master       relayproto.Identity
	worktreesDir string

	mu      sync.Mutex
	clients map[string]pinnedNodeClient
}

// pinnedNodeClient is the HTTP/2 client of one node, built for the endpoint it was dialled with.
type pinnedNodeClient struct {
	address     string
	fingerprint string
	client      *http.Client
}

var _ projecttreeoutbound.RemoteWorktreePort = (*nodeWorktreeBridge)(nil)

// newNodeWorktreeBridge builds the bridge. master is the identity this PC presents to every node, and worktreesDir is the
// folder the task worktrees are created in: a worktree is sent to its node relative to it.
func newNodeWorktreeBridge(tasks nodeWorktreeTasks, endpoints terminaloutbound.NodeEndpoints, master relayproto.Identity, worktreesDir string) *nodeWorktreeBridge {
	return &nodeWorktreeBridge{tasks: tasks, endpoints: endpoints, master: master, worktreesDir: worktreesDir, clients: map[string]pinnedNodeClient{}}
}

// nodeCall is one read of a node worktree: the folder on the node and the client that reaches it.
type nodeCall struct {
	folder string
	client *http.Client
	base   string
}

// call resolves the node of the task that scope names. A local task, an unknown or disabled node, and a worktree outside
// the worktrees folder are refused before any node is asked.
func (b *nodeWorktreeBridge) call(ctx context.Context, scope projecttreemodels.ProjectScope) (nodeCall, error) {
	task, err := b.tasks.Execute(ctx, tasksmodels.TaskIDFromUUID(scope.ID()))
	if err != nil {
		return nodeCall{}, fmt.Errorf("find the task: %w", err)
	}
	if !task.IsRemote() {
		return nodeCall{}, fmt.Errorf("la tarea %s no corre en un nodo", scope.ID().String())
	}
	folder, err := terminalresolver.NodeFolder(b.worktreesDir, task.WorktreePath)
	if err != nil {
		return nodeCall{}, fmt.Errorf("find the folder of the task on its node: %w", err)
	}
	endpoint, found, err := b.endpoints.Lookup(ctx, task.NodeID)
	if err != nil {
		return nodeCall{}, fmt.Errorf("read the relay node: %w", err)
	}
	if !found || !endpoint.Enabled {
		return nodeCall{}, fmt.Errorf("%w: el nodo %s", projecttreeerrors.NodeOffline(), task.NodeID)
	}
	return nodeCall{folder: folder, client: b.clientFor(endpoint), base: "https://" + endpoint.Address}, nil
}

// clientFor returns the client of a node. A node whose address or pinned fingerprint changed gets a new one.
func (b *nodeWorktreeBridge) clientFor(endpoint terminaloutbound.NodeEndpoint) *http.Client {
	b.mu.Lock()
	defer b.mu.Unlock()
	known, ok := b.clients[endpoint.ID]
	if ok && known.address == endpoint.Address && known.fingerprint == endpoint.Fingerprint {
		return known.client
	}
	if ok {
		known.client.CloseIdleConnections()
	}
	client := relayproto.NewClient(b.master, endpoint.Fingerprint)
	b.clients[endpoint.ID] = pinnedNodeClient{address: endpoint.Address, fingerprint: endpoint.Fingerprint, client: client}
	return client
}

// ReadFile reads one text file of the task worktree on its node.
func (b *nodeWorktreeBridge) ReadFile(ctx context.Context, scope projecttreemodels.ProjectScope, relative string) (projecttreemodels.ProjectFile, error) {
	c, err := b.call(ctx, scope)
	if err != nil {
		return projecttreemodels.ProjectFile{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, nodeReadTimeout)
	defer cancel()
	result, err := relayproto.WorktreeRead(callCtx, c.client, c.base, relayproto.WorktreeFileRequest{Path: c.folder, File: relative})
	if err != nil {
		return projecttreemodels.ProjectFile{}, nodeReadError(relative, err)
	}
	return projecttreemodels.ProjectFile{Name: path.Base(relative), Path: relative, Content: result.Content}, nil
}

// BaseContent returns the HEAD content of a file of the task worktree, or nil when git does not know it.
func (b *nodeWorktreeBridge) BaseContent(ctx context.Context, scope projecttreemodels.ProjectScope, relative string) (*string, error) {
	c, err := b.call(ctx, scope)
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, nodeReadTimeout)
	defer cancel()
	result, err := relayproto.WorktreeBase(callCtx, c.client, c.base, relayproto.WorktreeFileRequest{Path: c.folder, File: relative})
	if err != nil {
		return nil, nodeReadError(relative, err)
	}
	if !result.Found {
		return nil, nil //nolint:nilnil // git does not know the file: the answer is no baseline, not an error
	}
	content := result.Content
	return &content, nil
}

// CheckImage asks the node to validate an image of the task worktree, without its bytes.
func (b *nodeWorktreeBridge) CheckImage(ctx context.Context, scope projecttreemodels.ProjectScope, relative string) error {
	c, err := b.call(ctx, scope)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, nodeReadTimeout)
	defer cancel()
	if _, err := relayproto.WorktreeImage(callCtx, c.client, c.base, relayproto.WorktreeImageRequest{Path: c.folder, File: relative, CheckOnly: true}); err != nil {
		return nodeReadError(relative, err)
	}
	return nil
}

// ReadImage returns the bytes of an image of the task worktree; the caller sets its content type.
func (b *nodeWorktreeBridge) ReadImage(ctx context.Context, scope projecttreemodels.ProjectScope, relative string) (projecttreemodels.ProjectImage, error) {
	c, err := b.call(ctx, scope)
	if err != nil {
		return projecttreemodels.ProjectImage{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, nodeReadTimeout)
	defer cancel()
	result, err := relayproto.WorktreeImage(callCtx, c.client, c.base, relayproto.WorktreeImageRequest{Path: c.folder, File: relative})
	if err != nil {
		return projecttreemodels.ProjectImage{}, nodeReadError(relative, err)
	}
	return projecttreemodels.ProjectImage{Content: result.Content}, nil
}

// Changes lists the changes of the task worktree, as the node's git status reports them.
func (b *nodeWorktreeBridge) Changes(ctx context.Context, scope projecttreemodels.ProjectScope) ([]projecttreemodels.GitChange, error) {
	c, err := b.call(ctx, scope)
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, nodeReadTimeout)
	defer cancel()
	// The master asks for the cut list, so the node answers it flagged, and the refusal below is the typed one. A node that
	// refuses the list on its own (CodeTooManyEntries) keeps its generic refusal.
	result, err := relayproto.WorktreeChangesAllowingTruncated(callCtx, c.client, c.base, relayproto.WorktreePathRequest{Path: c.folder})
	if err != nil {
		return nil, nodeReadError("", err)
	}
	if result.Truncated {
		// The node holds the first of the changes only: the panel would show an incomplete list as the whole one.
		return nil, projecttreeerrors.RemoteChangesTruncated()
	}
	changes := make([]projecttreemodels.GitChange, 0, len(result.Changes))
	for _, change := range result.Changes {
		kind, ok := gitChangeKind(change.Kind)
		if !ok {
			return nil, fmt.Errorf("el nodo informó un cambio de tipo desconocido: %s", change.Kind)
		}
		changes = append(changes, projecttreemodels.GitChange{Path: change.Path, Kind: kind, Staged: change.Staged, Unstaged: change.Unstaged})
	}
	return changes, nil
}

// Files lists the files of the task worktree that git does not ignore.
func (b *nodeWorktreeBridge) Files(ctx context.Context, scope projecttreemodels.ProjectScope) ([]string, error) {
	c, err := b.call(ctx, scope)
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, nodeReadTimeout)
	defer cancel()
	result, err := relayproto.WorktreeFiles(callCtx, c.client, c.base, relayproto.WorktreePathRequest{Path: c.folder})
	if err != nil {
		return nil, nodeReadError("", err)
	}
	return result.Files, nil
}

// Search searches the text of the task worktree on its node, under the node's limits.
func (b *nodeWorktreeBridge) Search(ctx context.Context, scope projecttreemodels.ProjectScope, query projecttreemodels.ContentQuery) (projecttreemodels.ContentResult, error) {
	c, err := b.call(ctx, scope)
	if err != nil {
		return projecttreemodels.ContentResult{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, nodeReadTimeout)
	defer cancel()
	result, err := relayproto.WorktreeSearch(callCtx, c.client, c.base, relayproto.WorktreeSearchRequest{
		Path:          c.folder,
		Text:          query.Text(),
		Regex:         query.Regex(),
		CaseSensitive: query.CaseSensitive(),
		WholeWord:     query.WholeWord(),
	})
	if err != nil {
		return projecttreemodels.ContentResult{}, nodeReadError("", err)
	}
	contents := projecttreemodels.ContentResult{Files: make([]projecttreemodels.ContentFile, 0, len(result.Files)), Truncated: result.Truncated}
	for _, file := range result.Files {
		matches := make([]projecttreemodels.ContentMatch, 0, len(file.Matches))
		for _, match := range file.Matches {
			matches = append(matches, projecttreemodels.ContentMatch{Line: match.Line, Col: match.Col, Len: match.Len, Snippet: match.Snippet})
		}
		contents.Files = append(contents.Files, projecttreemodels.ContentFile{Path: file.Path, Total: file.Total, Matches: matches})
	}
	return contents, nil
}

// WriteFile saves a text file of the task worktree on its node. The node checks the version the editor loaded and refuses a
// file that changed since, so a conflict is the module's conflict with the version the node holds, and nothing is written.
func (b *nodeWorktreeBridge) WriteFile(ctx context.Context, scope projecttreemodels.ProjectScope, relative string, content string, version string, overwrite string) error {
	c, err := b.call(ctx, scope)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, nodeReadTimeout)
	defer cancel()
	result, err := relayproto.WorktreeWrite(callCtx, c.client, c.base, relayproto.WorktreeWriteRequest{
		Path:      c.folder,
		File:      relative,
		Content:   content,
		Version:   version,
		Overwrite: overwrite,
	})
	if err != nil {
		return nodeReadError(relative, err)
	}
	if result.Conflict {
		return projecttreeerrors.FileConflict(result.Version)
	}
	return nil
}

// SearchSymbols searches the declarations of the task worktree on its node, under the node's limits. A declaration the node
// sends without a valid name, kind, path or line is an error, never a result.
func (b *nodeWorktreeBridge) SearchSymbols(ctx context.Context, scope projecttreemodels.ProjectScope, query projecttreemodels.SymbolQuery) ([]projecttreemodels.Symbol, error) {
	c, err := b.call(ctx, scope)
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, nodeReadTimeout)
	defer cancel()
	result, err := relayproto.WorktreeSymbols(callCtx, c.client, c.base, relayproto.WorktreeSymbolsRequest{
		Path:  c.folder,
		Text:  query.Text(),
		Limit: query.Limit(),
	})
	if err != nil {
		return nil, nodeReadError("", err)
	}
	symbols := make([]projecttreemodels.Symbol, 0, len(result.Symbols))
	for _, wire := range result.Symbols {
		symbol, err := projecttreemodels.NewSymbol(wire.Name, projecttreemodels.SymbolKind(wire.Kind), wire.Path, wire.Line)
		if err != nil {
			return nil, fmt.Errorf("el nodo informó un símbolo inválido: %w", err)
		}
		symbols = append(symbols, symbol)
	}
	return symbols, nil
}

// Definitions asks the node for the candidates of a name in the task worktree, ranked by the node. A candidate the node sends
// without a valid name, kind, path, line or rank is an error, never a result.
func (b *nodeWorktreeBridge) Definitions(ctx context.Context, scope projecttreemodels.ProjectScope, name string, file string) (projecttreemodels.DefinitionResult, error) {
	c, err := b.call(ctx, scope)
	if err != nil {
		return projecttreemodels.DefinitionResult{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, nodeReadTimeout)
	defer cancel()
	result, err := relayproto.WorktreeDefinitions(callCtx, c.client, c.base, relayproto.WorktreeDefinitionsRequest{
		Path: c.folder,
		Name: name,
		File: file,
	})
	if err != nil {
		return projecttreemodels.DefinitionResult{}, nodeReadError(file, err)
	}
	definitions := make([]projecttreemodels.Definition, 0, len(result.Definitions))
	for _, wire := range result.Definitions {
		symbol, err := projecttreemodels.NewSymbol(wire.Name, projecttreemodels.SymbolKind(wire.Kind), wire.Path, wire.Line)
		if err != nil {
			return projecttreemodels.DefinitionResult{}, fmt.Errorf("el nodo informó un símbolo inválido: %w", err)
		}
		rank, ok := projecttreemodels.ParseDefinitionRank(wire.Rank)
		if !ok {
			return projecttreemodels.DefinitionResult{}, fmt.Errorf("el nodo informó un rango desconocido: %q", wire.Rank)
		}
		definition, err := projecttreemodels.NewDefinition(symbol, rank)
		if err != nil {
			return projecttreemodels.DefinitionResult{}, fmt.Errorf("el nodo informó una definición inválida: %w", err)
		}
		definitions = append(definitions, definition)
	}
	return projecttreemodels.DefinitionResult{Definitions: definitions, Truncated: result.Truncated}, nil
}

// Imports asks the node for the files the import on a line of the task worktree resolves to. A location the node sends without
// a valid path or line is an error, never a result.
func (b *nodeWorktreeBridge) Imports(ctx context.Context, scope projecttreemodels.ProjectScope, file string, line int) (projecttreemodels.ImportResult, error) {
	c, err := b.call(ctx, scope)
	if err != nil {
		return projecttreemodels.ImportResult{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, nodeReadTimeout)
	defer cancel()
	result, err := relayproto.WorktreeImports(callCtx, c.client, c.base, relayproto.WorktreeImportsRequest{
		Path: c.folder,
		File: file,
		Line: line,
	})
	if err != nil {
		return projecttreemodels.ImportResult{}, nodeReadError(file, err)
	}
	targets := make([]projecttreemodels.Location, 0, len(result.Targets))
	for _, wire := range result.Targets {
		location, err := projecttreemodels.NewLocation(wire.Path, wire.Line)
		if err != nil {
			return projecttreemodels.ImportResult{}, fmt.Errorf("el nodo informó una ubicación inválida: %w", err)
		}
		targets = append(targets, location)
	}
	return projecttreemodels.ImportResult{Targets: targets, Truncated: result.Truncated}, nil
}

// gitChangeKind maps the wire name of a change to its kind; it reports false for a name this PC does not know.
func gitChangeKind(wire string) (projecttreemodels.GitChangeKind, bool) {
	switch wire {
	case relayproto.ChangeModified:
		return projecttreemodels.GitChangeModified, true
	case relayproto.ChangeAdded:
		return projecttreemodels.GitChangeAdded, true
	case relayproto.ChangeUntracked:
		return projecttreemodels.GitChangeUntracked, true
	case relayproto.ChangeDeleted:
		return projecttreemodels.GitChangeDeleted, true
	case relayproto.ChangeRenamed:
		return projecttreemodels.GitChangeRenamed, true
	case relayproto.ChangeConflicted:
		return projecttreemodels.GitChangeConflicted, true
	}
	return 0, false
}

// nodeReadError maps a node refusal to the error the module gives for the same case on this PC, so the viewer shows the
// same message. A node that cannot be reached is reported as such.
func nodeReadError(relative string, err error) error {
	// A node that predates a route answers the router's plain 404: the master asks the user to update the node.
	if relayproto.IsRouteMissing(err) {
		return projecttreeerrors.NodeNeedsUpdate()
	}
	// A node that does not answer in time is slow, not offline: the deadline keeps its own error, and the caller reports a timeout.
	if errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var refusal *relayproto.RemoteError
	if !errors.As(err, &refusal) {
		return fmt.Errorf("%w: %w", projecttreeerrors.NodeOffline(), err)
	}
	switch refusal.Code {
	case relayproto.CodeInvalidPath:
		return projecttreeerrors.InvalidPath(relative)
	case relayproto.CodeOutsideRoots:
		return projecttreeerrors.PathOutsideRoot(relative)
	case relayproto.CodeNotFound:
		return projecttreeerrors.PathNotFound(relative)
	case relayproto.CodeNotAFile:
		return projecttreeerrors.NotAFile(relative)
	case relayproto.CodeFileTooLarge:
		return projecttreeerrors.FileTooLarge(relative)
	case relayproto.CodeNotText:
		return projecttreeerrors.NotText(relative)
	case relayproto.CodeInvalidRequest:
		return projecttreeerrors.InvalidSearch(refusal.Message)
	}
	return fmt.Errorf("el nodo rechazó la lectura: %w", err)
}
