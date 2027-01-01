// Package di is the composition root of the tasks module. It builds the adapters and the use cases from the
// resources the composition root provides, and mounts the routes the module owns (see SLICES.md).
package di

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/notify"
	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/modules/tasks/application"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	httpinbound "iworkflow/internal/modules/tasks/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/events"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/files"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/git"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/opener"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/probe"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/processes"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/agy"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/claude"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/codex"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/cursor"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/pi"
	terminalruntime "iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/runtime/terminal"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/storage"
	"iworkflow/internal/modules/tasks/infrastructure/background"
)

// Runtime identifiers. They are the values the agent settings store, and the gentle-shell runtime is the default.
const (
	runtimeGentleShell = "gentle-shell"
	runtimePi          = "pi"
	runtimeClaude      = "claude"
	runtimeCursor      = "cursor"
	runtimeAgy         = "agy"
	runtimeCodex       = "codex"
)

// RuntimeBinaries are the executables and the sessions folder the agent runtimes launch with. The composition
// root reads them from the configuration; every field is required.
type RuntimeBinaries struct {
	// GentleShell is the gentle-shell executable launched in RPC mode (the default runtime).
	GentleShell string
	// Pi is the pi executable launched in RPC mode.
	Pi string
	// Claude is the Claude Code executable launched in stream-json mode.
	Claude string
	// Cursor is the Cursor agent executable, launched as `agent acp`.
	Cursor string
	// CursorSessionsDir stores each task's Cursor session id, so that a resume continues it.
	CursorSessionsDir string
	// Agy is the Antigravity CLI executable, launched as `agy acp`.
	Agy string
	// AgySessionsDir stores each task's agy session id, so that a resume continues it.
	AgySessionsDir string
	// Codex is the Codex CLI executable: its TUI runs in the terminal of a task, and `codex app-server` runs its chat.
	Codex string
	// CodexThreadsDir stores each task's codex thread id, so that a resume of the chat continues it.
	CodexThreadsDir string
	// PiAgentDir is the agent directory of pi, where the packaged providers keep their extensions for the btw forks.
	PiAgentDir string
	// PiBtwExtensions replaces the extensions the btw forks of pi load. Empty keeps the discovery.
	PiBtwExtensions []string
}

// Deps are the resources the module needs from the composition root. The fields marked optional may be
// nil; every other field is required, because the use cases call it unconditionally.
type Deps struct {
	DB *sql.DB
	// Notices carries the notices of other modules to the page stream, and the toasts of terminal-mode tasks. Optional.
	Notices *notify.Hub
	// Workspaces reads the workspaces the tasks belong to; provided by the workspaces module.
	Workspaces outbound.WorkspaceLookup
	// AttachmentsDir is the folder the images of the tasks are stored in. The module creates it when missing.
	AttachmentsDir string
	// SideChannelDir is where the terminal agents report their lifecycle, one private folder per task. Optional:
	// empty leaves terminal tasks without lifecycle events.
	SideChannelDir string
	// HookExecutable is the executable the Claude Code hooks of the terminal tasks run to report their lifecycle.
	// Optional: empty resolves the running binary; when that fails, claude terminal tasks launch without events.
	HookExecutable string
	// WorktreesDir is the root of the task worktrees. Every worktree the module creates or removes lives
	// under it. The module creates the git adapter over it.
	WorktreesDir string
	// Binaries configure the agent runtimes. The module builds them, as the Rust tasks context does.
	Binaries RuntimeBinaries
	// ResolveRuntime replaces the agent a launch asks for with one installed on this machine, and fails with a user-facing
	// message when none is. Optional: nil launches exactly the agent asked for.
	ResolveRuntime func(ctx context.Context, requested string) (string, error)
	// Terminal runs the agents of the terminal view mode in their own terminal sessions. Optional: nil keeps every
	// task in chat. The composition root implements it over the terminal module, so tasks never imports it.
	Terminal outbound.InteractiveTerminal
	// NodeTerminal runs the TUI agents of the tasks that run on an irelay node, in a terminal session of the node. Optional:
	// nil refuses those launches. The composition root implements it over the terminal module and the node registry.
	NodeTerminal outbound.NodeAgentTerminal
	// TerminalView renders the xterm of a terminal session on the task page. Optional: nil keeps every task page in chat.
	// The composition root injects the component of the terminal module.
	TerminalView httpinbound.TerminalViewRenderer
	// DiffExplainer runs the ephemeral agent sessions that explain the diff of a task, with the default model.
	DiffExplainer outbound.DiffExplainer
	// LaunchSettings prepares the launch options of every start and resume from the agent settings.
	LaunchSettings outbound.LaunchSettings
	// Remote merges a task through its open merge request in the provider (code_hosting). Optional: nil
	// means every task is merged locally.
	Remote outbound.RemoteMerge
	// FileSearch lists the project files of a task for the @ completion of the composer. Optional: nil means
	// the completion finds nothing. The composition root supplies it, so the tasks module does not import the
	// module that searches the files.
	FileSearch httpinbound.FileSearch
	// WorkspaceFileSearch lists the project files of a workspace for the @ completion of the create task dialog.
	WorkspaceFileSearch httpinbound.WorkspaceFileSearch
	// Panels are the project views (tree, changes, file) the Files and Changes tabs of a task embed. Optional: nil
	// makes those tabs answer that they are not available.
	Panels httpinbound.ProjectPanels
	// AgentCatalog queries the available agent runtimes, models, thinking levels and profiles for forms. Optional.
	AgentCatalog outbound.AgentCatalogPort
	// HookStrip shows the status of the task hooks in the actions tab of a task and toggles their skip for it. Optional:
	// nil shows no strip. The composition root implements it with the task_hooks module.
	HookStrip outbound.HookStrip
	// TaskSearch is the search window of a running task over its worktree and its related projects. Optional: nil answers the
	// window as unavailable. The composition root implements it with the project_tree module.
	TaskSearch httpinbound.TaskSearcher
	// JiraPanel is the Jira panel of a task and whether the Jira tab is offered. Optional: nil hides the tab. The
	// composition root implements it with the jira module, which is built after this one.
	JiraPanel httpinbound.JiraPanels
	// DiscardListener is told when a task is discarded. Optional: nil tells no one. The composition root implements it
	// with the jira module, which is built after this one.
	DiscardListener outbound.DiscardListener
	// TaskMemory reads the recent memories of the Engram project of a task's workspace for the Memory panel of the detail
	// page. Optional: nil shows no panel. The composition root implements it with the engram module.
	TaskMemory outbound.TaskMemory
	// SidebarArranger groups the workspaces of the sidebar (pinned, groups, ungrouped). Optional: nil keeps the flat
	// list. The composition root implements it with the workspace_groups module.
	SidebarArranger outbound.SidebarArranger
	// NodeCatalog lists the irelay nodes a task may run on, for the run-on selector and to check the node of a task.
	// Optional: nil lists no nodes, so every task runs on this PC. The composition root implements it with the relay_nodes
	// module, which tasks never imports.
	NodeCatalog outbound.NodeCatalog
	// AgentViewMode gives the view mode a new task takes when the input names none: the user's default agent mode.
	// Optional: nil makes every new task a chat. The composition root implements it with the preferences module.
	AgentViewMode outbound.AgentViewModeDefault
	// NodeEndpoints looks up the address and the pinned fingerprint of the irelay nodes the master dials. Optional: nil keeps
	// every node not ready, so a task that runs on a node fails with werrors.ErrNodeNotReady. The composition root implements
	// it with the relay_nodes module.
	NodeEndpoints outbound.NodeEndpoints
	// RelayIdentity is the master certificate every node is dialed with. Used only together with NodeEndpoints.
	RelayIdentity relayproto.Identity
}

// nodeHosts are the ports the irelay nodes serve: the worktree hosts, the transfer of a task's base, the results brought back
// to the master, the folder listing of a remote task and the agent event streams. A nil port means no node is reachable.
type nodeHosts struct {
	worktrees outbound.RemoteWorktrees
	transfer  outbound.NodeTransfer
	results   outbound.NodeResults
	tree      outbound.NodeTree
	files     outbound.NodeFiles
	events    outbound.NodeEvents
	programs  outbound.NodePrograms
}

// remoteWorktreeHosts returns the ports of the irelay nodes. local is this PC's worktree host, which answers the synced
// results of the node tasks. Without a node lookup no node is reachable: the hosts refuse every node, there is no transfer
// and no event stream.
func remoteWorktreeHosts(deps Deps, local outbound.Worktree) nodeHosts {
	if deps.NodeEndpoints == nil {
		return nodeHosts{worktrees: host.NotReadyRemoteWorktrees{}, results: host.NotReadyNodeResults{}, tree: host.NotReadyNodeTree{}, files: host.NotReadyNodeFiles{}, programs: host.NotReadyNodePrograms{}}
	}
	relay := host.NewRelayRemote(deps.NodeEndpoints, deps.RelayIdentity, deps.WorktreesDir, local)
	return nodeHosts{worktrees: relay, transfer: relay, results: relay, tree: relay, files: relay, events: relay, programs: relay}
}

// chatViewMode is the default view mode when the composition root gives none: every new task is a chat.
type chatViewMode struct{}

// Default always answers chat.
func (chatViewMode) Default(context.Context) (models.AgentViewMode, error) {
	return models.AgentViewModeChat, nil
}

// Module exposes the use cases, the agent event sink the runtimes report to, the live event bus and
// the stream handlers. The event queue starts a worker goroutine: call ShutdownEvents when the
// application stops. The agents the module starts are stopped with StopAgents.
type Module struct {
	Get      *application.GetTask
	List     *application.ListTasks
	ListDone *application.ListDoneTasks
	Create   *application.CreateTask
	Update   *application.UpdateTask
	// ListRelatedProjects returns the workspaces a task relates to (the edit and create forms and the agent context).
	ListRelatedProjects *application.ListTaskRelatedProjects
	Delete              *application.DeleteTask
	AnswerDialog        *application.AnswerDialog
	GetSubagents        *application.GetTaskSubagents
	DeleteWorkspace     *application.DeleteWorkspaceTasks
	// WorkspaceUnfinished tells whether a workspace has tasks that are neither merged nor discarded.
	WorkspaceUnfinished *application.WorkspaceUnfinishedTasks
	AgentEvents         *application.HandleAgentEvent
	Lifecycle           *application.TaskLifecycle
	// NodeEvents follows the agent event streams of the enabled irelay nodes until the application stops. It is run by the
	// composition root, with the other background loops of the module.
	NodeEvents background.NodeEventsConfig
	// The agent life cycle of a task: start, messages, mode, abort and the terminal actions. Finish, reset and
	// discard stop the agent of the task and remove its worktree.
	Start        *application.StartTask
	Send         *application.SendMessage
	SetAgentMode *application.SetAgentMode
	Abort        *application.AbortTask
	Finish       *application.FinishTask
	Reset        *application.ResetTask
	Discard      *application.DiscardTask
	// RunTime is how long the agent worked on a task, and CommittedDiff its commits against the base. The Jira panel
	// proposes worklogs from both.
	RunTime       *application.GetTaskRunTime
	CommittedDiff *application.GetTaskCommittedDiff
	// Reconcile marks the tasks a restart interrupted; the composition root runs it once at start-up.
	Reconcile *application.ReconcileTasks
	// The git side: the worktree port (cached diffs) and the use cases over it.
	Worktrees outbound.Worktree
	// NodeTransfer sends the base of a task to its irelay node, before the node creates the worktree. Nil when no node lookup
	// is configured.
	NodeTransfer outbound.NodeTransfer
	// ListTree lists one folder of a remote task's worktree on its node: the file tree of the task (S5).
	ListTree       *application.ListTaskTree
	GetDiff        *application.GetTaskDiff
	Merge          *application.MergeTask
	SweepWorktrees *application.SweepOrphanWorktrees
	// PendingResultSync retries the results of the remote tasks that are still pending on the master: the copy is fetched
	// and the node cleans up. The composition root runs background.RunResultSyncLoop with it.
	PendingResultSync *application.NodeResultSync
	ListBranches      *application.ListWorkspaceBranches
	// The attachments of a task: create, update, delete and the download of the stored images.
	ListAttachments *application.ListTaskAttachments
	GetAttachment   *application.GetTaskAttachment
	Cleanup         *application.AttachmentCleanup
	// Attachments serves the content of the stored images. Routes mounts it.
	Attachments *httpinbound.AttachmentHandler
	// The files of the worktrees, read and saved from the diff view.
	GetFile  *application.GetTaskFile
	SaveFile *application.SaveTaskFile
	// EventSink is what the agent runtimes report their events to: queued, so that a slow database
	// never blocks a runtime reader. Flush and ShutdownEvents belong to it.
	EventSink *application.QueuedAgentEventSink
	// Subscriber gives the live observers a subscription to the published events.
	Subscriber outbound.TaskEventSubscriber
	// Streams serves the task and board event streams. Routes mounts them.
	Streams *httpinbound.TaskStreams
	// Board serves the board tabs (Tabs) and the htmx endpoints of the list and the create dialog (Routes).
	Board *httpinbound.BoardHandlers
	// Detail serves the detail tab of a task (Tabs).
	Detail *httpinbound.DetailHandlers
	// Diff serves the diff tab of a task and the view its layout controls swap.
	Diff *httpinbound.DiffHandlers
	// Composer serves the message box of the detail page: the message, the mode switch and the file suggestions.
	Composer *httpinbound.ComposerHandlers
	// Btw asks the read-only side questions of a task by forking its session; BtwHandlers serves its conversations. The forks
	// are stopped by CloseBtw.
	Btw         *application.Btw
	BtwHandlers *httpinbound.BtwHandlers
	// Graph serves the dependency graph and node positions.
	Graph *httpinbound.GraphHandlers
	// The dependency graph of the board (slice C): the edges, the node positions and the successor trigger.
	// Successors starts the tasks whose predecessors met their trigger. The composition root runs
	// background.RunGraphLoop with it in a goroutine it owns, and stops that loop through its context.
	AddDependency    *application.AddTaskDependency
	RemoveDependency *application.RemoveTaskDependency
	DetachFromGraph  *application.DetachTaskFromGraph
	GetGraph         *application.GetTaskGraph
	SetPosition      *application.SetTaskPosition
	Successors       *application.TriggerSuccessors
	// The resume of the tasks stopped by a usage limit (slice G). ResumeTask is the manual resume and
	// ResumeRateLimited is the sweep the resume loop runs (background.RunResumeLoop).
	ResumeTask        *application.ResumeTask
	ResumeRateLimited *application.ResumeRateLimitedTasks
	// PruneMerged deletes the merged tasks older than a week; the prune loop runs it (background.RunPruneLoop).
	PruneMerged *application.PruneMergedTasks
	// PruneSetting serves the checkbox that switches the prune off; the settings screen shows its card.
	PruneSetting *httpinbound.PruneSettingHandlers
	// TaskFile serves the inline editor of a file of the diff view (the Edit button of its cards).
	TaskFile *httpinbound.TaskFileHandlers
	// OpenPath opens the paths of the disk that the chat links to.
	OpenPath *httpinbound.OpenPathHandlers
	// TaskSearch answers the search window of a running task: its results and the preview of a hit.
	TaskSearch *httpinbound.TaskSearchHandlers

	runtime          outbound.AgentRuntime
	relatedRestarter *application.RelatedProjectsRestarter
	explainDiff      *application.ExplainDiff
}

// NewModule wires the adapters into the use cases. It fails when a required dependency is missing,
// so that a partial composition cannot start.
func NewModule(deps Deps) (*Module, error) {
	if err := deps.validate(); err != nil {
		return nil, err
	}
	attachmentStorage, err := storage.NewFsAttachmentStorage(deps.AttachmentsDir)
	if err != nil {
		return nil, fmt.Errorf("tasks module: %w", err)
	}
	gitAdapter, err := git.NewWorktreeAdapter(deps.WorktreesDir)
	if err != nil {
		return nil, fmt.Errorf("tasks module: %w", err)
	}
	agentRuntime, err := newAgentRuntime(deps.Binaries, deps.ResolveRuntime, deps.Terminal, deps.NodeTerminal, deps.SideChannelDir, resolveHookExecutable(deps.HookExecutable))
	if err != nil {
		return nil, fmt.Errorf("tasks module: %w", err)
	}
	// The node capability of the runtime is wired explicitly: a runtime without it fails the composition here, not every
	// remote start later.
	nodeAgents, err := requireNodeAgents(agentRuntime)
	if err != nil {
		return nil, fmt.Errorf("tasks module: %w", err)
	}
	// Diffs are read through the cache; every other git call goes to the adapter underneath. The router sends each call to
	// the host of its task's node: this PC for a local task. The hosts of the nodes are relay hosts when a node lookup is
	// configured, and refuse every node otherwise.
	localWorktrees := git.NewCachingWorktree(gitAdapter)
	hosts := remoteWorktreeHosts(deps, localWorktrees)
	remoteWorktrees, nodeTransfer, nodeResults, nodeTree := hosts.worktrees, hosts.transfer, hosts.results, hosts.tree
	worktrees := host.NewWorktreeRouter(localWorktrees, remoteWorktrees)
	clock := application.Clock(func() time.Time { return time.Now().UTC() })
	newUUID := application.UUIDGenerator(uuid.NewRandom)

	// The main repository retries transient (busy) errors with the bounded policy, as the Rust version does.
	repository := persistence.NewRetryingTaskRepository(
		persistence.NewTaskRepository(deps.DB, persistence.Clock(clock)),
		persistence.BoundedRetryPolicy(),
		persistence.Clock(clock),
		persistence.ContextSleep,
	)
	// The bus is owned by the module: the lifecycle publishes to it and the streams subscribe to it.
	bus := events.NewEventBus(events.DefaultCapacity)
	// A task without a view mode of its own follows the default agent mode of the user, read whenever it is needed.
	viewModes := deps.AgentViewMode
	if viewModes == nil {
		viewModes = chatViewMode{}
	}
	lifecycle := application.NewTaskLifecycle(repository, bus, deps.Workspaces, clock).WithViewModes(viewModes)
	lifecycle.SetTaskProjects(persistence.NewTaskProjectRepository(deps.DB))
	// The master copies of the node tasks are merged and released through the node result port (T7b).
	lifecycle.SetNodeResults(nodeResults)
	agentEvents := application.NewHandleAgentEvent(lifecycle, clock)
	// The notices of terminal-mode tasks reach every open page through the same hub as the other live notices.
	agentEvents.SetToaster(deps.Notices)
	// The claude session each agent reports is kept per task: the btw questions fork it, and a new session forgets it.
	agentSessions := persistence.NewTaskAgentSessionRepository(deps.DB)
	agentEvents.SetAgentSessions(agentSessions)
	getTask := application.NewGetTask(lifecycle)
	getEvents := application.NewGetTaskEvents(repository)
	graph := persistence.NewTaskGraphRepository(deps.DB, persistence.Clock(clock))
	attachments := persistence.NewTaskAttachmentRepository(deps.DB, persistence.Clock(clock))
	relatedProjects := persistence.NewTaskRelatedProjectRepository(deps.DB)
	listRelatedProjects := application.NewListTaskRelatedProjects(relatedProjects, deps.Workspaces)
	relatedLaunch := application.NewPrepareRelatedLaunch(listRelatedProjects, probe.NewRelatedProjectProbe())
	relatedLaunch.SetAttachments(attachments, attachmentStorage)
	taskFiles := files.NewFsTaskFile()
	getAttachment := application.NewGetTaskAttachment(attachments, attachmentStorage)
	cleanup := application.NewAttachmentCleanup(attachments, attachmentStorage)
	eventSink := application.NewQueuedAgentEventSink(agentEvents, application.DefaultEventQueueCapacity)
	// The agent events of the nodes reach the same sink as the local agents' events (S11). The task of a node event is the
	// active task of the node whose worktree folder the event names.
	nodeEvents := background.NodeEventsConfig{
		Nodes:  deps.NodeCatalog,
		Events: hosts.events,
		Tasks: background.NewNodeWorktreeTasks(func(ctx context.Context) ([]models.Task, error) {
			return repository.ListActive(ctx, nil)
		}, deps.WorktreesDir, clock, background.NodeWorktreeTTL),
		Sink: eventSink,
		Tick: background.NodeEventsTick,
	}
	// A live agent is restarted when related projects are added to it. The guard keeps the exit of that restart from
	// being recorded as a crash, and the idle hook starts the restart once the agent is idle.
	restartGuard := application.NewRestartGuard()
	agentEvents.SetRestartGuard(restartGuard)
	retryWatch := application.NewRetryWatch()
	agentEvents.SetRetryWatch(retryWatch)
	relatedRestarter := application.NewRelatedProjectsRestarter(lifecycle, worktrees, agentRuntime, deps.LaunchSettings, eventSink, relatedLaunch, eventSink, restartGuard)
	agentEvents.SetIdleHook(relatedRestarter.TaskIdle)

	// The start use case is the one the UI and the graph trigger share, so that every start claims the task the same way.
	start := application.NewStartTask(lifecycle, worktrees, agentRuntime, deps.LaunchSettings, eventSink, attachments, attachmentStorage, relatedLaunch, newUUID, clock)
	start.SetRemoteWorktrees(remoteWorktrees)
	start.SetNodePrograms(hosts.programs)
	start.SetNodeTransfer(gitAdapter, nodeTransfer)
	start.SetNodeAgents(nodeAgents)
	successors := application.NewTriggerSuccessors(repository, graph, start, clock)
	send := application.NewSendMessage(lifecycle, agentRuntime)
	resumeTask := application.NewResumeTask(lifecycle, worktrees, agentRuntime, deps.LaunchSettings, eventSink, relatedLaunch)
	newSession := application.NewNewSession(lifecycle, worktrees, agentRuntime, deps.LaunchSettings, eventSink, relatedLaunch, eventSink, restartGuard)
	newSession.SetAgentSessions(agentSessions)
	start.SetAgentSessions(agentSessions)
	resumeRateLimited := application.NewResumeRateLimitedTasks(lifecycle, agentRuntime, resumeTask, send)
	resumeRateLimited.SetRetryWatch(retryWatch)
	// The create, edit and delete of the board are the same use cases the module exposes; each is built once.
	createTask := application.NewCreateTask(lifecycle, worktrees, start, attachments, relatedProjects, attachmentStorage, newUUID, clock)
	createTask.SetTaskProjects(persistence.NewTaskProjectRepository(deps.DB))
	createTask.SetNodeCatalog(deps.NodeCatalog)
	updateTask := application.NewUpdateTask(lifecycle, attachments, attachmentStorage, newUUID)
	updateTask.SetNodeCatalog(deps.NodeCatalog)
	listProjects := application.NewListTaskProjects(persistence.NewTaskProjectRepository(deps.DB))
	deleteTask := application.NewDeleteTask(lifecycle, attachmentStorage)
	addDependency := application.NewAddTaskDependency(lifecycle, graph, successors)
	listAttachments := application.NewListTaskAttachments(attachments)
	getGraph := application.NewGetTaskGraph(graph)
	detachFromGraph := application.NewDetachTaskFromGraph(graph, successors)
	setPosition := application.NewSetTaskPosition(graph)
	runningRuntimes, _ := agentRuntime.(outbound.RunningRuntimeLocator) // without it the card shows the stored agent
	board := httpinbound.NewBoardHandlers(httpinbound.BoardUseCases{
		List:                application.NewListTasks(repository),
		ListDone:            application.NewListDoneTasks(repository),
		Get:                 getTask,
		CreateLinked:        application.NewCreateLinkedTask(createTask, addDependency, getGraph),
		Update:              updateTask,
		Start:               start,
		Delete:              deleteTask,
		ListAttachments:     listAttachments,
		ListBranches:        application.NewListWorkspaceBranches(lifecycle, worktrees),
		ListRelatedProjects: listRelatedProjects,
		ListProjects:        listProjects,
		Workspaces:          deps.Workspaces,
		GetGraph:            getGraph,
		SetPosition:         setPosition,
		DetachFromGraph:     detachFromGraph,
		AgentCatalog:        deps.AgentCatalog,
		NodeCatalog:         deps.NodeCatalog,
		NodeRuntimes:        application.NewNodeRuntimes(nodeAgents, hosts.programs),
		DirtyWorkspace:      application.NewWorkspaceDirty(lifecycle, worktrees),
		SidebarArranger:     deps.SidebarArranger,
		RunningRuntimes:     runningRuntimes,
	}, clock)
	abortTask := application.NewAbortTask(lifecycle, agentRuntime)
	finishTask := application.NewFinishTask(lifecycle, worktrees, agentRuntime, cleanup)
	// A remote task's result is brought back to the master once it is committed on the node (S10). Its pending state is in
	// the task storage, so the retry loop finds it again after a restart of the master.
	resultSync := application.NewNodeResultSync(lifecycle, worktrees, nodeResults, repository, clock)
	finishTask.SetResultSync(resultSync)
	// The router also answers the OS pid of the live agent, which the popup leaves out of the process list.
	agentLocator, _ := agentRuntime.(outbound.AgentProcessLocator) // a runtime without pids lists the agent too
	finishTask.SetProcessCloser(processes.NewWorktreeCloser(agentLocator))
	deleteWorkspaceTasks := application.NewDeleteWorkspaceTasks(lifecycle, worktrees, attachmentStorage)
	deleteWorkspaceTasks.SetRuntime(agentRuntime)
	resetTask := application.NewResetTask(lifecycle, worktrees, agentRuntime)
	resetTask.SetAgentSessions(agentSessions)
	discardTask := application.NewDiscardTask(lifecycle, worktrees, agentRuntime)
	discardTask.SetAgentSessions(agentSessions)
	discardTask.SetDiscardListener(deps.DiscardListener)
	mergeTask := application.NewMergeTask(lifecycle, worktrees, successors, deps.Remote)
	getSubagents := application.NewGetTaskSubagents(lifecycle, agentRuntime)
	committedDiff := application.NewGetTaskCommittedDiff(lifecycle, worktrees)
	// The btw questions fork the session of the task with the same router that runs the agents, so they share its
	// process registry and its shutdown. A router that cannot fork a session is a wiring error, not a runtime refusal.
	btwRuntime, ok := agentRuntime.(outbound.BtwRuntime)
	if !ok {
		return nil, fmt.Errorf("tasks module: %w", errBtwRuntime)
	}
	btwQuestions := persistence.NewTaskBtwQuestionRepository(deps.DB)
	btw := application.NewBtw(lifecycle, agentRuntime, btwRuntime, btwQuestions, clock, newUUID)
	btw.SetAgentSessions(agentSessions)
	btwHandlers := httpinbound.NewBtwHandlers(btw)
	// The Memory panel is built only when its port is wired, so a missing port leaves the panel out instead of failing.
	var memory httpinbound.TaskMemoryLister
	if deps.TaskMemory != nil {
		memory = application.NewListTaskMemory(deps.TaskMemory, deps.Workspaces)
	}
	detail := httpinbound.NewDetailHandlers(httpinbound.DetailUseCases{
		ViewModes:           lifecycle,
		Get:                 getTask,
		Events:              getEvents,
		ListAttachments:     listAttachments,
		Start:               start,
		Abort:               abortTask,
		Resume:              resumeTask,
		NewSession:          newSession,
		Finish:              finishTask,
		Reset:               resetTask,
		Discard:             discardTask,
		Delete:              deleteTask,
		Panels:              deps.Panels,
		CommittedDiff:       committedDiff,
		JiraPanel:           deps.JiraPanel,
		Terminal:            deps.Terminal,
		TerminalView:        deps.TerminalView,
		Merge:               mergeTask,
		MergePreview:        application.NewPreviewMerge(lifecycle, deps.Remote),
		Subagents:           getSubagents,
		SetRelatedProjects:  application.NewSetTaskRelatedProjects(lifecycle, relatedProjects, listRelatedProjects, probe.NewRelatedProjectProbe(), relatedRestarter),
		ListRelatedProjects: listRelatedProjects,
		Workspaces:          deps.Workspaces,
		ListProjects:        listProjects,
		HookStrip:           deps.HookStrip,
		Memory:              memory,
		Capabilities:        agentRuntime,
		BtwLive:             btw,
		BtwQuestions:        btw,
		BtwAsk:              btw,
	}, clock)
	explainDiff := application.NewExplainDiff(deps.DiffExplainer)
	diff := httpinbound.NewDiffHandlers(httpinbound.DiffUseCases{
		Get:     getTask,
		Diff:    application.NewGetTaskDiff(lifecycle, worktrees),
		Explain: explainDiff,
	})
	setAgentMode := application.NewSetAgentMode(lifecycle, agentRuntime)
	answerDialog := application.NewAnswerDialog(lifecycle, agentRuntime)
	composer := httpinbound.NewComposerHandlers(httpinbound.ComposerUseCases{
		Send:            send,
		Mode:            setAgentMode,
		History:         getEvents,
		Answer:          answerDialog,
		Task:            getTask,
		RelatedProjects: listRelatedProjects,
		Projects:        listProjects,
	}, deps.FileSearch, deps.WorkspaceFileSearch, deps.Workspaces)
	removeDependency := application.NewRemoveTaskDependency(graph, successors)
	listTasks := application.NewListTasks(repository)
	listDoneTasks := application.NewListDoneTasks(repository)
	prunePreference := persistence.NewPrunePreferenceRepository(deps.DB)
	graphHandlers := httpinbound.NewGraphHandlers(httpinbound.GraphUseCases{
		GetGraph:         getGraph,
		AddDependency:    addDependency,
		RemoveDependency: removeDependency,
		DetachFromGraph:  detachFromGraph,
		SetPosition:      setPosition,
		ListTasks:        listTasks,
		ListDoneTasks:    listDoneTasks,
	}, clock)

	// The file use cases are exposed on the module and also serve the inline editor of the diff view.
	getFile := application.NewGetTaskFile(lifecycle, taskFiles)
	getFile.SetNodeFiles(hosts.files)
	saveFile := application.NewSaveTaskFile(lifecycle, taskFiles, gitAdapter)
	saveFile.SetNodeFiles(hosts.files, remoteWorktrees)
	return &Module{
		Get:                 getTask,
		List:                application.NewListTasks(repository),
		ListDone:            application.NewListDoneTasks(repository),
		Create:              createTask,
		Update:              updateTask,
		ListRelatedProjects: listRelatedProjects,
		Delete:              deleteTask,
		AnswerDialog:        answerDialog,
		GetSubagents:        getSubagents,
		RunTime:             application.NewGetTaskRunTime(repository, clock),
		CommittedDiff:       committedDiff,
		DeleteWorkspace:     deleteWorkspaceTasks,
		WorkspaceUnfinished: application.NewWorkspaceUnfinishedTasks(repository),
		Start:               start,
		Send:                send,
		SetAgentMode:        setAgentMode,
		Abort:               abortTask,
		Finish:              finishTask,
		Reset:               resetTask,
		Discard:             discardTask,
		Reconcile:           application.NewReconcileTasks(lifecycle, worktrees),
		ListAttachments:     listAttachments,
		GetAttachment:       getAttachment,
		Cleanup:             cleanup,
		Attachments:         httpinbound.NewAttachmentHandler(getAttachment),
		GetFile:             getFile,
		SaveFile:            saveFile,
		Worktrees:           worktrees,
		NodeTransfer:        nodeTransfer,
		GetDiff:             application.NewGetTaskDiff(lifecycle, worktrees),
		ListTree:            application.NewListTaskTree(lifecycle, nodeTree),
		Merge:               mergeTask,
		SweepWorktrees:      application.NewSweepOrphanWorktrees(repository, worktrees),
		PendingResultSync:   resultSync,
		ListBranches:        application.NewListWorkspaceBranches(lifecycle, worktrees),
		Lifecycle:           lifecycle,
		AgentEvents:         agentEvents,
		EventSink:           eventSink,
		NodeEvents:          nodeEvents,
		Subscriber:          bus,
		Streams:             httpinbound.NewTaskStreams(bus).WithNotices(deps.Notices),
		Board:               board,
		Detail:              detail,
		Diff:                diff,
		Composer:            composer,
		Btw:                 btw,
		BtwHandlers:         btwHandlers,
		Graph:               graphHandlers,
		AddDependency:       addDependency,
		RemoveDependency:    removeDependency,
		DetachFromGraph:     detachFromGraph,
		GetGraph:            getGraph,
		SetPosition:         setPosition,
		Successors:          successors,
		ResumeTask:          resumeTask,
		ResumeRateLimited:   resumeRateLimited,
		PruneMerged:         application.NewPruneMergedTasks(lifecycle, attachmentStorage, prunePreference),
		PruneSetting:        httpinbound.NewPruneSettingHandlers(prunePreference),
		TaskFile:            httpinbound.NewTaskFileHandlers(httpinbound.TaskFileUseCases{Read: getFile, Write: saveFile}),
		TaskSearch:          httpinbound.NewTaskSearchHandlers(httpinbound.TaskSearchUseCases{Tasks: getTask, Search: deps.TaskSearch}),
		OpenPath:            newOpenPathHandlers(lifecycle, worktrees, getFile, taskFiles, listRelatedProjects),
		runtime:             agentRuntime,
		explainDiff:         explainDiff,
		relatedRestarter:    relatedRestarter,
	}, nil
}

// resolveHookExecutable returns the executable the Claude hooks run: the configured one, else the running binary. When the
// running binary is unknown the hooks are left empty, so claude terminal tasks still launch, without events.
func resolveHookExecutable(configured string) string {
	if configured != "" {
		return configured
	}
	executable, err := os.Executable()
	if err != nil {
		slog.Warn("the running binary is unknown; claude terminal tasks run without lifecycle events", "error", err)
		return ""
	}
	return executable
}

// requireNodeAgents returns the node capability of the agent runtime. It fails when the runtime does not implement it, so a
// composition that hides the capability cannot start.
func requireNodeAgents(runtime outbound.AgentRuntime) (outbound.NodeAgents, error) {
	agents, ok := runtime.(outbound.NodeAgents)
	if !ok {
		return nil, errors.New("the agent runtime does not say which agents run on an irelay node (outbound.NodeAgents)")
	}
	return agents, nil
}

// newAgentRuntime builds the router over the five runtime adapters. There is no default runtime: a launch that names
// none is rejected, and an unknown identifier is reported as unknown. hookExecutable is what the Claude hooks run.
func newAgentRuntime(binaries RuntimeBinaries, resolveRuntime func(context.Context, string) (string, error), terminal outbound.InteractiveTerminal, nodes outbound.NodeAgentTerminal, sideChannelDir, hookExecutable string) (outbound.AgentRuntime, error) {
	gentleShellID, err := parseRuntimeID(runtimeGentleShell)
	if err != nil {
		return nil, err
	}
	piID, err := parseRuntimeID(runtimePi)
	if err != nil {
		return nil, err
	}
	claudeID, err := parseRuntimeID(runtimeClaude)
	if err != nil {
		return nil, err
	}
	cursorID, err := parseRuntimeID(runtimeCursor)
	if err != nil {
		return nil, err
	}
	agyID, err := parseRuntimeID(runtimeAgy)
	if err != nil {
		return nil, err
	}
	codexID, err := parseRuntimeID(runtimeCodex)
	if err != nil {
		return nil, err
	}
	claudeAdapter := claude.NewStreamRuntimeAdapter(binaries.Claude)
	runtimes := map[models.RuntimeID]outbound.AgentRuntime{
		gentleShellID: pi.NewRpcRuntimeAdapter(binaries.GentleShell),
		piID:          pi.NewRpcRuntimeAdapter(binaries.Pi),
		claudeID:      claudeAdapter,
		cursorID:      cursor.NewCursorAcpRuntimeAdapter(binaries.Cursor, binaries.CursorSessionsDir),
		agyID:         agy.NewAgyAcpRuntimeAdapter(binaries.Agy, binaries.AgySessionsDir),
		codexID:       codex.NewAppServerRuntimeAdapter(binaries.Codex, binaries.CodexThreadsDir),
	}
	router, err := runtime.NewAgentRuntimeRouter(runtimes)
	if err != nil {
		return nil, fmt.Errorf("agent runtime router: %w", err)
	}
	// Each runtime answers its btw questions with its own adapter. The two pi programs fork their sessions with the same
	// class, each with its own binary; claude keeps its fork; codex forks its chat thread through its app-server.
	piBtw := pi.BtwConfig{AgentDir: binaries.PiAgentDir, Extensions: binaries.PiBtwExtensions}
	router, err = router.WithBtw(map[models.RuntimeID]outbound.BtwRuntime{
		gentleShellID: pi.NewBtwRuntimeAdapter(binaries.GentleShell, piBtw),
		piID:          pi.NewBtwRuntimeAdapter(binaries.Pi, piBtw),
		claudeID:      claudeAdapter,
		codexID:       codex.NewBtwRuntimeAdapter(binaries.Codex),
	})
	if err != nil {
		return nil, fmt.Errorf("agent runtime router: %w", err)
	}
	if resolveRuntime != nil {
		router = router.WithResolver(toRouterResolver(resolveRuntime))
	}
	if terminal == nil {
		return router, nil
	}
	// The three programs share one terminal port, so they share its single exit handler.
	gentleShellTUI := terminalruntime.NewTerminalAgentRuntime(terminal, binaries.GentleShell, terminalruntime.GentleShellNodeProgram)
	piTUI := terminalruntime.NewTerminalAgentRuntime(terminal, binaries.Pi, terminalruntime.PiNodeProgram)
	claudeTUI := terminalruntime.NewClaudeTerminalRuntime(terminal, binaries.Claude, hookExecutable)
	codexTUI := terminalruntime.NewCodexTerminalRuntime(terminal, binaries.Codex, hookExecutable)
	if nodes != nil {
		// Claude Code, pi and gentle-shell run on a node in their terminal UI. Cursor and agy have no terminal UI here, so they
		// are refused there (their runtimes have no node terminal).
		claudeTUI.WithNodeTerminal(nodes)
		piTUI.WithNodeTerminal(nodes)
		gentleShellTUI.WithNodeTerminal(nodes)
		codexTUI.WithNodeTerminal(nodes)
	}
	// gentle-shell and pi share one CLI (both are driven through the same RPC adapter above), so both load the
	// same extension with -e. Claude gets its hooks from a per-task settings file instead.
	if sideChannelDir != "" {
		gentleShellTUI.WithSideChannel(sideChannelDir)
		piTUI.WithSideChannel(sideChannelDir)
		claudeTUI.WithSideChannel(sideChannelDir)
		codexTUI.WithSideChannel(sideChannelDir)
	}
	terminalruntime.DispatchExits(terminal, gentleShellTUI, piTUI, claudeTUI, codexTUI)
	router, err = router.WithInteractive(map[models.RuntimeID]outbound.AgentRuntime{
		gentleShellID: gentleShellTUI,
		piID:          piTUI,
		claudeID:      claudeTUI,
		codexID:       codexTUI,
	})
	if err != nil {
		return nil, fmt.Errorf("agent runtime router: %w", err)
	}
	return router, nil
}

// toRouterResolver adapts the string-based resolver of the composition root to the router's typed one.
func toRouterResolver(resolve func(context.Context, string) (string, error)) runtime.RuntimeResolver {
	return func(ctx context.Context, requested models.RuntimeID) (models.RuntimeID, error) {
		resolved, err := resolve(ctx, requested.String())
		if err != nil {
			return models.RuntimeID{}, err
		}
		if resolved == requested.String() {
			return requested, nil
		}
		id, err := parseRuntimeID(resolved)
		if err != nil {
			return models.RuntimeID{}, err
		}
		return id, nil
	}
}

// parseRuntimeID reads the identifier of a runtime the module names itself.
func parseRuntimeID(raw string) (models.RuntimeID, error) {
	id, err := models.ParseRuntimeID(raw)
	if err != nil {
		return models.RuntimeID{}, fmt.Errorf("runtime %q: %w", raw, err)
	}
	return id, nil
}

// errMissingDependency is returned when a required dependency of the module is nil or empty.
var errMissingDependency = errors.New("tasks module: missing dependency")

// errBtwRuntime is returned when the agent runtime router cannot fork a session for a btw question.
var errBtwRuntime = errors.New("the agent runtime does not answer btw questions")

// validate reports the first required dependency that is nil or empty.
func (d Deps) validate() error {
	required := []struct {
		name    string
		missing bool
	}{
		{"DB", d.DB == nil},
		{"Workspaces", d.Workspaces == nil},
		{"AttachmentsDir", d.AttachmentsDir == ""},
		{"WorktreesDir", d.WorktreesDir == ""},
		{"Binaries.GentleShell", d.Binaries.GentleShell == ""},
		{"Binaries.Pi", d.Binaries.Pi == ""},
		{"Binaries.Claude", d.Binaries.Claude == ""},
		{"Binaries.Cursor", d.Binaries.Cursor == ""},
		{"Binaries.CursorSessionsDir", d.Binaries.CursorSessionsDir == ""},
		{"LaunchSettings", d.LaunchSettings == nil},
		{"DiffExplainer", d.DiffExplainer == nil},
	}
	for _, dependency := range required {
		if dependency.missing {
			return fmt.Errorf("%w: %s", errMissingDependency, dependency.name)
		}
	}
	return nil
}

// Routes mounts the live streams and the attachment content. It satisfies web.Module, so the composition root
// mounts it under the same access and token middlewares as the other modules.
func (m *Module) Routes(r chi.Router) {
	r.Get(httpinbound.BoardEventsRoute, m.Streams.BoardEvents)
	r.Get(httpinbound.AttachmentRoute, m.Attachments.Serve)
	m.Board.Mount(r)
	m.Detail.Mount(r)
	m.Diff.Mount(r)
	m.Composer.Mount(r)
	m.BtwHandlers.Mount(r)
	m.Graph.Mount(r)
	m.PruneSetting.Mount(r)
	m.TaskFile.Mount(r)
	m.OpenPath.Mount(r)
	m.TaskSearch.Mount(r)
}

// Sidebar returns the board part of the sidebar: the workspaces and the tasks that need the user.
func (m *Module) Sidebar(ctx context.Context) templ.Component {
	return m.Board.Sidebar(ctx)
}

// Tabs returns the dock routes the module owns: the board, at the home address and per workspace, the detail
// and the diff of a task. The composition root registers them before the not-migrated catch-alls.
func (m *Module) Tabs() []dock.Route {
	return append(append(m.Board.Tabs(), m.Detail.Tabs()...), m.Diff.Tabs()...)
}

// CloseRestarts refuses the restarts of agents for related projects and waits for the ones under way. Call it on
// shutdown, before StopAgents, so that no restart starts an agent after the agents were stopped.
func (m *Module) CloseRestarts() {
	m.relatedRestarter.Close()
}

// CloseExplanations cancels the diff explanations under way and waits for them. Call it on shutdown, before
// StopAgents, so that no explanation session outlives the agents.
func (m *Module) CloseExplanations() {
	m.explainDiff.Close()
}

// CloseBtw cancels the btw forks under way and waits for them. Call it on shutdown, before StopAgents, so that no fork
// outlives the agents.
func (m *Module) CloseBtw() {
	m.Btw.Close()
}

// AgentRuntime is the agent runtime router the tasks launch with. The composition root hands it to features that
// run an agent of their own (the task hooks) so that they share one process registry and one shutdown.
func (m *Module) AgentRuntime() outbound.AgentRuntime {
	return m.runtime
}

// StopAgents stops every live agent. Call it on shutdown, after the background loops have stopped, so that no
// agent outlives the process. It is best effort.
func (m *Module) StopAgents(ctx context.Context) {
	m.runtime.StopAll(ctx)
}

// WaitWorktreeCleanup waits for the background removals of worktrees started so far. Call it on shutdown,
// after the worktree removals are done, so that no trashed folder is left behind.
func (m *Module) WaitWorktreeCleanup(ctx context.Context) {
	m.Worktrees.WaitForCleanup(ctx)
}

// FlushEvents waits until every event the runtimes reported so far is processed and persisted.
func (m *Module) FlushEvents() {
	m.EventSink.Flush()
}

// ShutdownEvents stops the event queue after processing what it holds. Call it once, when the
// application stops; events reported afterwards are processed inline.
func (m *Module) ShutdownEvents() {
	m.EventSink.Shutdown()
}

// userHome is the home folder that a leading ~ of a path in the chat stands for. Without it, "~" paths do not open.
func userHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// newOpenPathHandlers wires the links to the disk of the chat: opening a path with the system, previewing an image and, for a
// file the file panel can show, the panel target of the file. The worktree port tells which repository folder of a
// multi-project task holds a relative link. The panel target is read through the file readers of the panel, so it never
// reads a file the panel would not show.
func newOpenPathHandlers(lifecycle *application.TaskLifecycle, worktrees outbound.Worktree, own application.TaskFileReader, taskFiles outbound.TaskFile, related application.RelatedWorkspaceLister) *httpinbound.OpenPathHandlers {
	open := application.NewOpenTaskPath(lifecycle, opener.NewOSOpener(), userHome(), worktrees)
	preview := application.NewPreviewTaskImage(lifecycle, opener.NewFileImageReader(), userHome())
	fileLink := application.NewOpenTaskFileLink(lifecycle, own, taskFiles, related, userHome())
	return httpinbound.NewOpenPathHandlers(open).WithPreview(preview).WithFileLink(fileLink)
}
