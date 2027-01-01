// Package app is the composition root: it builds the feature modules, wires their ports to each other
// and assembles the HTTP router (the dock shell, every module's routes and the shared middlewares).
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"iworkflow/internal/core/clilogin"
	"iworkflow/internal/core/components"
	"iworkflow/internal/core/config"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/core/listen"
	"iworkflow/internal/core/logfile"
	"iworkflow/internal/core/notify"
	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/restart"
	"iworkflow/internal/core/web"
	agentsettingsbackground "iworkflow/internal/modules/agent_settings/infrastructure/background"
	agentsettingsdi "iworkflow/internal/modules/agent_settings/infrastructure/di"
	agentsettingspages "iworkflow/internal/modules/agent_settings/presentation/pages"
	agentsfilesdi "iworkflow/internal/modules/agents_files/infrastructure/di"
	agentsfilespages "iworkflow/internal/modules/agents_files/presentation/pages"
	botsdi "iworkflow/internal/modules/bots/infrastructure/di"
	botscomponents "iworkflow/internal/modules/bots/presentation/components"
	botsstate "iworkflow/internal/modules/bots/presentation/state"
	cloudaccountspersistence "iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/persistence"
	cloudaccountsdi "iworkflow/internal/modules/cloud_accounts/infrastructure/di"
	codehostingapp "iworkflow/internal/modules/code_hosting/application"
	codehostingmodels "iworkflow/internal/modules/code_hosting/domain/models"
	codehostingdi "iworkflow/internal/modules/code_hosting/infrastructure/di"
	datahomeoutbound "iworkflow/internal/modules/data_home/domain/ports/outbound"
	datahomesystem "iworkflow/internal/modules/data_home/infrastructure/adapters/outbound/system"
	datahomedi "iworkflow/internal/modules/data_home/infrastructure/di"
	engramdi "iworkflow/internal/modules/engram/infrastructure/di"
	jiradi "iworkflow/internal/modules/jira/infrastructure/di"
	logssystem "iworkflow/internal/modules/logs/infrastructure/adapters/outbound/system"
	logsdi "iworkflow/internal/modules/logs/infrastructure/di"
	memoriesdi "iworkflow/internal/modules/memories/infrastructure/di"
	openwithdi "iworkflow/internal/modules/open_with/infrastructure/di"
	prefsinbound "iworkflow/internal/modules/preferences/infrastructure/adapters/inbound"
	prefssystem "iworkflow/internal/modules/preferences/infrastructure/adapters/outbound/system"
	prefsdi "iworkflow/internal/modules/preferences/infrastructure/di"
	prefspages "iworkflow/internal/modules/preferences/presentation/pages"
	prefsstate "iworkflow/internal/modules/preferences/presentation/state"
	projecttreesymbols "iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/symbols"
	projecttreedi "iworkflow/internal/modules/project_tree/infrastructure/di"
	projecttreestate "iworkflow/internal/modules/project_tree/presentation/state"
	relayapp "iworkflow/internal/modules/relay_nodes/application"
	relayerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	relaydi "iworkflow/internal/modules/relay_nodes/infrastructure/di"
	summariesdi "iworkflow/internal/modules/summaries/infrastructure/di"
	summariespages "iworkflow/internal/modules/summaries/presentation/pages"
	summariesstate "iworkflow/internal/modules/summaries/presentation/state"
	taskhookssystem "iworkflow/internal/modules/task_hooks/infrastructure/adapters/outbound/system"
	taskhooksdi "iworkflow/internal/modules/task_hooks/infrastructure/di"
	taskhookscomponents "iworkflow/internal/modules/task_hooks/presentation/components"
	taskhooksstate "iworkflow/internal/modules/task_hooks/presentation/state"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksinbound "iworkflow/internal/modules/tasks/infrastructure/adapters/inbound"
	tasksdi "iworkflow/internal/modules/tasks/infrastructure/di"
	taskscomponents "iworkflow/internal/modules/tasks/presentation/components"
	terminalmodels "iworkflow/internal/modules/terminal/domain/models"
	terminaloutbound "iworkflow/internal/modules/terminal/domain/ports/outbound"
	terminalresolver "iworkflow/internal/modules/terminal/infrastructure/adapters/outbound/resolver"
	terminaldi "iworkflow/internal/modules/terminal/infrastructure/di"
	terminalcomponents "iworkflow/internal/modules/terminal/presentation/components"
	terminalpages "iworkflow/internal/modules/terminal/presentation/pages"
	transcriptiondi "iworkflow/internal/modules/transcription/infrastructure/di"
	usagelimitsdi "iworkflow/internal/modules/usage_limits/infrastructure/di"
	workspacebranchesdi "iworkflow/internal/modules/workspace_branches/infrastructure/di"
	workspacegroupsdi "iworkflow/internal/modules/workspace_groups/infrastructure/di"
	workspacesdi "iworkflow/internal/modules/workspaces/infrastructure/di"
	workspacespages "iworkflow/internal/modules/workspaces/presentation/pages"
)

// Deps are the process-level inputs of the composition root.
type Deps struct {
	DB     *sql.DB
	Config config.Config
	Logger *slog.Logger
	// StaticDir holds the built assets served under /static/.
	StaticDir string
	// Listen describes the address the server listens on and whether it demands the token.
	Listen listen.Info
	// Preferences are the saved settings read before the server starts (see LoadPreferences).
	Preferences Preferences
	// Restart is the handle the settings screen uses to ask for a restart.
	Restart *restart.Handle
	// Version is the build version shown in the sidebar footer; empty hides it.
	Version string
	// EngramURL is the base URL of the Engram HTTP API (IWF_ENGRAM_URL). Optional: empty or invalid keeps the feature off.
	EngramURL string
	// RelayIdentity is the master certificate the relay nodes pin (see relayproto.LoadOrCreateIdentity). The zero value
	// leaves every node unreachable; the tests compose the app without it.
	RelayIdentity relayproto.Identity
}

// App is the assembled server: the router and the modules it mounts.
type App struct {
	version       string
	logger        *slog.Logger
	staticDir     string
	guard         *prefsinbound.AccessGuard
	prefs         *prefsdi.Module
	dataHome      *datahomedi.Module
	workspaces    *workspacesdi.Module
	transcription *transcriptiondi.Module
	terminal      *terminaldi.Module
	engram        *engramdi.Module
	tasks         *tasksdi.Module
	taskHooks     *taskhooksdi.Module
	codeHosting   *codehostingdi.Module
	summaries     *summariesdi.Module
	bots          *botsdi.Module
	cliLogins     *clilogin.Runner
	cloudAccounts *cloudaccountsdi.Module
	projectTree   *projecttreedi.Module
	// taskSearch answers the search of a task over its worktree and its related projects; relatedFiles mounts the guarded
	// editor of their files.
	taskSearch   *taskSearch
	relatedFiles relatedFiles
	loops        *taskLoops
	warmRuntimes func(ctx context.Context)
	// stopRuntimeProbes stops the background probes of the installed agents at shutdown and waits for them.
	stopRuntimeProbes func()
	refreshModels     agentsettingsbackground.ModelRefresher
	modules           []web.Module
	dock              *dock.Handlers
}

// New composes the modules. The order matters only for the ports the modules share: the workspaces
// and agents_files modules need each other, so the project lookup is bound after both are built, and the
// workspaces and tasks modules need each other, so the workspace cascade is bound once tasks exists.
// New starts nothing: Start runs the tasks startup steps and the background loops.
func New(ctx context.Context, deps Deps) (*App, error) {
	guard := prefsinbound.NewAccessGuard(deps.Preferences.Token, deps.Listen.TokenRequired, deps.Logger)

	projects := &projectLookup{}
	agentsFiles := agentsfilesdi.NewModule(agentsfilesdi.Deps{
		DB:         deps.DB,
		StorageDir: deps.Config.AgentsFilesDir,
		Projects:   projects,
		Logger:     deps.Logger,
	})
	// Engram is optional: without a valid IWF_ENGRAM_URL both ports stay nil, and the screens show no Engram part.
	engram, memoryPort, taskMemory, memoryProvider := composeEngram(deps.DB, deps.EngramURL, deps.Logger)
	// The client points at the effective address before the first request. This reads one setting and makes no network call.
	if _, err := engram.Apply.Apply(ctx); err != nil {
		deps.Logger.Warn("cannot apply the engram address", "error", err)
	}
	workspaceTasks := &workspaceTasksBridge{}
	workspaceAgents := &workspaceRuntimes{}
	// The groups module needs the workspaces module and the workspaces screens need the groups: bound once both exist.
	workspaceGroupDirectory := &workspaceGroupDirectory{}
	workspaces := workspacesdi.NewModule(workspacesdi.Deps{
		DB:            deps.DB,
		HomeDir:       deps.Config.HomeDir,
		Tasks:         workspaceTasks,
		AgentsFiles:   &agentsFilesBridge{module: agentsFiles},
		AgentRuntimes: workspaceAgents,
		Memory:        memoryPort,
		Groups:        workspaceGroupDirectory,
		Logger:        deps.Logger,
	})
	projects.list = workspaces.List
	projects.get = workspaces.Get

	shellPicker := &executablePicker{}
	// The mode prompt waits for the agent prompt: the gate is bound once the agent settings module exists, below.
	agentChoice := &agentChoiceGate{}
	prefs := prefsdi.NewModule(prefsdi.Deps{
		DB:          deps.DB,
		Logger:      deps.Logger,
		Guard:       guard,
		Network:     prefssystem.NewNetworkDetector(deps.Logger),
		Runtime:     prefssystem.NewServerRuntime(deps.Listen),
		Restarter:   prefssystem.NewServerRestarter(deps.Restart),
		Picker:      shellPicker,
		AgentChoice: agentChoice,
	})
	notices := notify.NewHub()
	// The CLI sign-ins of the subscription providers and of the agent settings run in one runner: Shutdown ends them with the
	// rest of the app, and at most one sign-in runs per CLI.
	cliLogins := clilogin.NewRunner()
	settings := agentsettingsdi.NewModule(agentsettingsdi.Dependencies{
		Notifier:           settingsNotifier{hub: notices},
		DB:                 deps.DB,
		GentleShellBin:     deps.Config.GentleShellBin,
		PiBin:              deps.Config.PiBin,
		CursorBin:          deps.Config.CursorBin,
		ClaudeBin:          deps.Config.ClaudeBin,
		AgyBin:             deps.Config.AgyBin,
		CodexBin:           deps.Config.CodexBin,
		CLILogins:          cliLogins,
		GentlePiConfigHome: deps.Config.GentlePiConfigHome,
		Logger:             deps.Logger,
	})
	agentChoice.bind(settings.IsAgentChosen, settings.ListRuntimes)
	workspaceAgents.list = settings.ListRuntimes

	// The remote merge is shared: the tasks module merges through it and code_hosting binds its use case to it.
	remoteMerge := codehostingapp.NewRemoteMerge()
	fileSearch := &taskFileSearch{}
	panels := &taskPanels{}
	// The search window of a task is composed after the project_tree module, which is built after the tasks module: the port
	// is given to the tasks module now and gets its search below.
	searchWindow := &taskSearchPort{}
	// The Jira tab of a task needs the jira module, which is built after tasks: the panel is bound once it exists.
	jiraPanel := &taskJiraPanel{}
	// A discarded task frees its Jira issue; bound once the jira module exists, like the panel.
	jiraRelease := &taskDiscardJiraRelease{logger: deps.Logger}
	// A merged merge/pull request is linked in the Jira issue of its task; bound once the jira module exists.
	mergedJiraLink := &mergedRequestJiraLink{}
	// The hooks module needs the agent runtime of the tasks module, so the strip is created first and bound once the
	// hooks module exists.
	hookStrip := NewTaskHooksStrip()
	// The workspace groups of the sidebar: the module is built before tasks, whose sidebar arranges the workspaces with it.
	workspaceGroups := workspacegroupsdi.NewModule(deps.DB, &workspaceGroupCatalog{list: workspaces.List})
	workspaceGroupDirectory.assigned = workspaceGroups.Assigned
	workspaceGroupDirectory.list = workspaces.List
	workspaceGroupDirectory.move = workspaceGroups.Move
	// The agents of the terminal view mode run in sessions of the terminal module, which is built after tasks: the bridge
	// is attached to its port below.
	agentTerminal := newDetachedTerminalAgentBridge()
	// The TUI agents of the tasks on an irelay node run in sessions of the nodes, through the same bridge.
	agentNodeTerminal := newDetachedNodeAgentTerminal(agentTerminal)
	// The relay nodes card reads the registry and probes the nodes with the master identity. The tasks offer the enabled
	// nodes as the places a task can run on, so the module is built before them; it needs nothing from the tasks.
	relayNodes := relaydi.NewModule(relaydi.Deps{DB: deps.DB, Identity: deps.RelayIdentity, MasterIdentity: newRelayMasterIdentity(deps.RelayIdentity), Now: time.Now, Logger: deps.Logger})
	diffExplainer := &diffExplainerBridge{}
	tasks, err := tasksdi.NewModule(tasksdi.Deps{ //nolint:contextcheck // the terminal port reports agent ends with no request context; the exit handler is set up here and runs detached
		DiffExplainer:  diffExplainer,
		NodeCatalog:    &taskNodeCatalog{list: relayNodes.Nodes()},
		NodeEndpoints:  &taskNodeEndpoints{get: relayNodes.Lookup()},
		RelayIdentity:  deps.RelayIdentity,
		HookStrip:      hookStrip,
		DB:             deps.DB,
		Notices:        notices,
		Workspaces:     &taskWorkspaceLookup{get: workspaces.Get, list: workspaces.List, listRuntimes: settings.ListRuntimes},
		AttachmentsDir: deps.Config.AttachmentsDir,
		SideChannelDir: deps.Config.SideChannelDir,
		WorktreesDir:   deps.Config.WorktreesDir,
		Binaries: tasksdi.RuntimeBinaries{
			GentleShell:       deps.Config.GentleShellBin,
			Pi:                deps.Config.PiBin,
			Claude:            deps.Config.ClaudeBin,
			Cursor:            deps.Config.CursorBin,
			CursorSessionsDir: deps.Config.CursorSessionsDir,
			Agy:               deps.Config.AgyBin,
			AgySessionsDir:    deps.Config.AgySessionsDir,
			Codex:             deps.Config.CodexBin,
			CodexThreadsDir:   deps.Config.CodexThreadsDir,
			PiAgentDir:        deps.Config.PiAgentDir,
			PiBtwExtensions:   deps.Config.PiBtwExtensions,
		},
		ResolveRuntime: installedRuntimeResolver(settings.ResolveRuntime),
		LaunchSettings: &launchSettings{prepareLaunch: settings.PrepareLaunch},
		AgentCatalog: &agentCatalogBridge{
			getSettings:  settings.GetAgentSettings,
			modelCatalog: settings.ModelCatalog,
			listProfiles: settings.ListProfiles,
			listRuntimes: settings.ListRuntimes,
			resolve:      settings.ResolveRuntime,
		},
		Remote:              &remoteMergeBridge{inner: remoteMerge},
		FileSearch:          fileSearch.Files,
		WorkspaceFileSearch: fileSearch.WorkspaceFiles,
		Panels:              panels,
		TaskSearch:          searchWindow,
		JiraPanel:           jiraPanel,
		DiscardListener:     jiraRelease,
		TaskMemory:          taskMemory,
		SidebarArranger:     &sidebarArranger{layouts: workspaceGroups.Arrange},
		AgentViewMode:       newTaskViewModeBridge(prefs.GetDefaultAgentMode),
		// The xterm of a terminal task is the terminal module's component; tasks only receives the renderer.
		Terminal:     agentTerminal,
		NodeTerminal: agentNodeTerminal,
		TerminalView: terminalcomponents.TerminalView,
	})
	if err != nil {
		return nil, fmt.Errorf("compose tasks: %w", err)
	}
	workspaceTasks.deleteAll = tasks.DeleteWorkspace
	workspaceTasks.unfinished = tasks.WorkspaceUnfinished

	// The task hooks run around the start and the finish of the task, through the lifecycle port of the tasks use
	// cases. Their agent sessions launch through the agent runtime and the launch settings of the tasks module.
	hookSession := NewTaskHooksAgentSession(&launchSettings{prepareLaunch: settings.PrepareLaunch}, tasks.AgentRuntime())
	diffExplainer.Bind(hookSession)
	taskHooks := taskhooksdi.NewModule(taskhooksdi.Deps{
		DB:           deps.DB,
		Clock:        taskhookssystem.NewClock(),
		AgentSession: hookSession,
		Workspaces:   &taskHooksWorkspaces{get: workspaces.Get},
		Projects:     &taskHooksProjects{list: workspaces.List},
	})
	hookStrip.Bind(taskHooks.ListTaskHookState, taskHooks.SetTaskHookSkipped)

	// The files, changes and searches of a task on an irelay node are read through the node, with the identity of this PC.
	// The bridge finds the node and the folder of the worktree on it: the project_tree module never sees either.
	nodeWorktrees := newNodeWorktreeBridge(tasks.Get, &terminalNodeEndpoints{get: relayNodes.Lookup()}, deps.RelayIdentity, deps.Config.WorktreesDir)
	projectTree := projecttreedi.NewModule(projecttreedi.Deps{ //nolint:contextcheck // the symbol index outlives every request: its loop is owned by the searcher and stopped at shutdown
		Workspaces:      &workspaceRoots{get: workspaces.Get},
		Tasks:           &taskRootLookup{get: tasks.Get},
		NodeDirectories: &taskTreeBridge{list: tasks.ListTree},
		NodeWorktrees:   nodeWorktrees,
		Symbols:         projecttreesymbols.Config{IndexDir: projecttreesymbols.DefaultIndexDir(deps.Config.DataDir)},
	})
	fileSearch.search = projectTree.SearchFiles
	// The symbol index follows the changes of the tasks and workspaces. The listeners are registered here, where every module
	// is composed; the modules never see the index. A started or finished task signals after its hooks ran.
	symbolChanges := newSymbolIndexBridge(projectTree.Symbols(), newSymbolIndexLookups(tasks, workspaces))
	tasks.Lifecycle.OnTaskEnded(symbolChanges.taskEnded)
	tasks.AgentEvents.SetIdleHook(symbolChanges.agentIdle)
	workspaceTasks.onDelete = symbolChanges.workspaceDeleted
	// The search window of a task spans its worktree and its related projects: the composition root joins the two modules,
	// which never import each other. The editor of a related file is served by project_tree under the guard of this root.
	search := newTaskSearch(taskSearchDeps{Tasks: tasks.Get, Related: tasks.ListRelatedProjects, Files: projectTree.SearchEverywhere, Symbols: projectTree.SearchSymbols, Reader: projectTree.ReadFile})
	searchWindow.inner = search
	related := relatedFiles{access: search, editors: func(routes projecttreestate.FileRoutes) relatedEditor { return projectTree.RoutedFiles(routes) }}
	fileSearch.tasks = tasks.Get
	panels.inner = projectTree
	// The PR/MR tab reads the repositories of a multi-project task, so it is bound with the tasks lookups.
	panels.get = tasks.Get
	panels.lifecycle = tasks.Lifecycle
	panels.workspaces = workspaces.Get
	codeHosting := codehostingdi.NewModule(codehostingdi.Deps{
		DB:             deps.DB,
		Tasks:          &taskSourceLookup{get: tasks.Get, workspaces: workspaces.Get, lifecycle: tasks.Lifecycle},
		RemoteMerge:    remoteMerge,
		MergedObserver: mergedJiraLink,
	})
	terminal := terminaldi.NewModule(terminaldi.Dependencies{
		WorkspaceResolver: workspaceTargets(workspaces.Get),
		TaskResolver:      terminalTaskTargets(taskTargets(tasks.Get), tasks.Get.Execute, deps.Config.WorktreesDir),
		HomeDir:           deps.Config.HomeDir,
		ShellSource:       terminalShellSource(prefs.GetTerminalShell, deps.Logger),
		Logger:            deps.Logger,
		// The terminals of the tasks on an irelay node are opened on that node with the identity of this PC.
		RemoteNodes:    &terminalNodeEndpoints{get: relayNodes.Lookup()},
		RemoteIdentity: deps.RelayIdentity,
	})
	// The agent of a task on a node needs the folder of the task on that node, so the bridge resolves targets as the
	// terminal module does for the task terminals.
	agentTerminal.attach(terminal.Pty(), terminalTaskTargets(taskTargets(tasks.Get), tasks.Get.Execute, deps.Config.WorktreesDir))
	agentNodeTerminal.attach(terminal.RemoteTerminals())
	jiraModule := jiradi.NewModule(jiradi.Deps{
		DB:         deps.DB,
		Tasks:      &jiraTaskCreation{create: tasks.Create},
		Workspaces: &jiraWorkspaceCatalog{list: workspaces.List, branches: tasks.ListBranches},
		TaskInfo:   &jiraTaskInfo{get: tasks.Get, runTime: tasks.RunTime, diff: tasks.CommittedDiff},
	})
	jiraPanel.inner = jiraModule
	jiraRelease.inner = jiraModule.ReleaseTaskIssue
	mergedJiraLink.inner = jiraModule.AddTaskLink
	// The link names the project of the request when the task has several: the tasks lookups tell which those are.
	mergedJiraLink.multiProject = taskSeveralProjects(tasks.Get, tasks.Lifecycle)
	mergedJiraLink.logger = deps.Logger

	// The work summaries read the tasks, the links and the messages of the agents, and run the agent that describes
	// each task, only through the ports bound here.
	summaries := summariesdi.NewModule(summariesdi.Deps{
		Tasks:        &summariesTaskSource{active: tasks.List, done: tasks.ListDone, get: tasks.Get, workspaces: workspaces.Get},
		Links:        newSummariesLinkResolver(jiraModule.GetTaskIssue, codeHosting.GetTaskMergeRequest),
		Replies:      newSummariesReplySource(tasks.Lifecycle.Repository(), tasks.FlushEvents),
		DB:           deps.DB,
		Agent:        &summariesAgent{session: hookSession},
		AgentCatalog: &summariesAgentCatalog{runtimes: settings.ListRuntimes, models: settings.ModelCatalog},
		Dir:          filepath.Join(deps.Config.DataDir, "summaries"),
	})
	lifecycleHooks := newLifecycleHooks(taskHooks.RunHooks)
	signalled := withSymbolChanges(lifecycleHooks, projectTree.Symbols().Changed, projectTree.Symbols().Prewarm)
	tasks.Start.SetLifecycleHooks(signalled)
	tasks.Finish.SetLifecycleHooks(signalled)

	openWith := openwithdi.NewModule(openwithdi.Deps{
		DB:        deps.DB,
		Worktrees: &openWithWorktrees{get: tasks.Get, lifecycle: tasks.Lifecycle, workspaces: workspaces.Get},
	})
	shellPicker.pick = openWith.Pick.Execute

	transcription := transcriptiondi.NewModule(transcriptiondi.Deps{
		ModelDir: deps.Config.ASRModelDir,
		Logger:   deps.Logger,
	})

	usageLimits := usagelimitsdi.NewModule(usagelimitsdi.Deps{
		ClaudeCredentialsPath: deps.Config.ClaudeCredentialsPath,
		ClaudeUsageURL:        deps.Config.ClaudeUsageURL,
		CodexSessionsDir:      deps.Config.CodexSessionsDir,
	})

	dataHome := datahomedi.NewModule(datahomedi.Deps{
		Mover:       datahomesystem.NewHomeMoverAdapter(runtime.GOOS, os.Getenv, time.Now, deps.Logger.Info),
		ActiveTasks: &dataHomeActiveTasks{list: tasks.List.Execute},
		Restarter:   prefssystem.NewServerRestarter(deps.Restart),
	})

	logs := logsdi.NewModule(logsdi.Deps{Reader: logssystem.NewFileLogReader(logfile.DefaultPath(deps.Config.DataDir))})

	// The memories tabs read workspaces and the memory provider only through ports bound here.
	memories := memoriesdi.NewModule(memoriesdi.Deps{
		Workspaces: &memoriesWorkspaceLookup{get: workspaces.Get},
		Tasks:      &memoriesTaskLookup{get: tasks.Get},
		Provider:   memoryProvider,
	})

	// The branch tab reads the workspace path and base branch and the live task branches only through ports bound here.
	branches := workspacebranchesdi.NewModule(workspacebranchesdi.Deps{
		Workspaces: &branchWorkspaces{get: workspaces.Get},
		Tasks:      &branchTaskBranches{list: tasks.List},
	})

	// The bot schedules run in the background loops, which Start opens and Shutdown waits for. The data folder comes from
	// the config; the module keeps its files under <data folder>/bots. Its screens are built before the dock registry.
	// The cloud accounts are the bots' own integrations: the module is built before the bots, and the bot catalog it lists the
	// bots with is bound to the bots module once that exists.
	cloudBots := &cloudBotCatalog{}
	cloudAccounts, err := cloudaccountsdi.NewModule(cloudaccountsdi.Deps{
		DB:    deps.DB,
		Vault: cloudaccountspersistence.NewSecretVault(deps.DB),
		Bots:  cloudBots,
	})
	if err != nil {
		return nil, fmt.Errorf("compose cloud accounts: %w", err)
	}
	integrations, err := botIntegrations(codeHosting, jiraModule)
	if err != nil {
		return nil, fmt.Errorf("compose bot integrations: %w", err)
	}
	// The workspaces are the only ones the bots may be given: the bots module reads them through this port, never by import.
	var managedSearch botsdi.ModuleOption
	if deps.Config.ManagedSearch {
		managedSearch = botsdi.WithManagedSearch()
	}
	// The managed search dialog waits for the mode and agent questions, which are the preferences' and agent settings'.
	searchGate := &searchConsentGate{mode: prefs.IsDefaultAgentModeChosen, agent: agentChoice}
	bots, err := botsdi.NewModule(deps.DB, deps.Config.DataDir, nil, botsdi.WithCLILogins(cliLogins), managedSearch, //nolint:contextcheck // the knowledge jobs take the app context through WithLifetime below.
		botsdi.WithIntegrations(integrations...), botsdi.WithIntegrationSources(cloudBotSourceOf(cloudAccounts)),
		botsdi.WithWorkspaces(&botWorkspaces{list: workspaces.List}),
		botsdi.WithTasks(newBotTasks(tasks)),
		botsdi.WithWorkspaceRegistry(&botWorkspaceRegistry{register: workspaces.Register}),
		botsdi.WithAppAddresses(botAppAddresses(deps.Listen)...),
		// The bots' folder picker browses the folders of the server the registration picker browses (see workspaces FolderBrowser).
		botsdi.WithFolderBrowser(workspaces.FolderBrowser()),
		// The background ingests of the knowledge sources end with the app: shutdown waits for them (see shutdownSteps).
		botsdi.WithLifetime(ctx),
		botsdi.WithFirstRunGate(searchGate), botsdi.WithLogger(deps.Logger))
	if err != nil {
		return nil, fmt.Errorf("compose bots: %w", err)
	}
	cloudBots.list = bots.ListBots.Execute

	routes := make([]dock.Route, 0, 24)
	// The board owns the home address, so it precedes the not-migrated catch-alls below.
	routes = append(routes, tasks.Tabs()...)
	routes = append(routes, agentsFiles.Tabs()...)
	routes = append(routes, workspaces.Tabs()...)
	routes = append(routes, workspaceGroups.Tabs()...)
	routes = append(routes, memories.Tabs()...)
	routes = append(routes, branches.Tabs()...)
	routes = append(routes, taskHooks.Tabs()...)
	routes = append(routes, projectTree.Tabs()...)
	routes = append(routes, settings.Tabs(settingsSections(settings, tasks, codeHosting, jiraModule, dataHome, logs, engram, relayNodes, cloudAccounts))...)
	// The terminal tabs must precede the not-migrated catch-alls: the first matching pattern wins.
	routes = append(routes, terminal.Tabs()...)
	routes = append(routes, jiraModule.Tabs()...)
	routes = append(routes, summaries.Tabs()...)
	routes = append(routes, bots.Tabs()...)
	routes = append(routes, notMigratedRoutes()...)
	registry, err := dock.NewRegistry(routes...)
	if err != nil {
		return nil, fmt.Errorf("register dock tabs: %w", err)
	}

	return &App{
		version:           deps.Version,
		logger:            deps.Logger,
		staticDir:         deps.StaticDir,
		guard:             guard,
		prefs:             prefs,
		dataHome:          dataHome,
		workspaces:        workspaces,
		transcription:     transcription,
		terminal:          terminal,
		engram:            engram,
		tasks:             tasks,
		taskHooks:         taskHooks,
		codeHosting:       codeHosting,
		summaries:         summaries,
		bots:              bots,
		cliLogins:         cliLogins,
		projectTree:       projectTree,
		taskSearch:        search,
		relatedFiles:      related,
		loops:             newTaskLoops(),
		warmRuntimes:      settings.WarmRuntimes,
		stopRuntimeProbes: settings.StopRuntimeProbes,
		refreshModels:     settings.RefreshModelCatalog,
		cloudAccounts:     cloudAccounts,
		modules:           []web.Module{engram, relayNodes, prefs, dataHome, logs, agentsFiles, workspaces, branches, taskHooks, settings, projectTree, codeHosting, terminal, tasks, workspaceGroups, jiraModule, openWith, transcription, usageLimits, summaries, bots, cloudAccounts},
		dock:              dock.NewHandlers(registry, emptyGroup()),
	}, nil
}

// Shutdown releases what the modules hold while the server runs, in the order of the Rust main. The caller
// stops the HTTP server first, so no request starts work meanwhile. It stops the background loops and waits for
// them, stops every live agent, waits for the worktree removals, persists the pending agent events, and last kills
// the live terminal sessions, so no shell outlives the process. Each step has its own budget of shutdownStepTimeout,
// so a slow step cannot starve the ones after it; ctx is the global upper bound. A step that runs out of its budget is
// reported and the next one still runs.
func (a *App) Shutdown(ctx context.Context) error {
	return runShutdownSteps(ctx, shutdownStepTimeout, a.shutdownSteps())
}

// shutdownSteps are the steps of Shutdown, in order.
func (a *App) shutdownSteps() []shutdownStep {
	return []shutdownStep{
		{name: "stop the background loops", run: a.stopLoops},
		{name: "stop the runtime probes", run: func(context.Context) error {
			if a.stopRuntimeProbes != nil {
				a.stopRuntimeProbes()
			}
			return nil
		}},
		{name: "wait for the knowledge sources", run: func(context.Context) error { a.bots.CloseKnowledge(); return nil }},
		{name: "wait for the model listings", run: func(context.Context) error { a.bots.CloseModelListings(); return nil }},
		{name: "wait for the related projects restarts", run: func(context.Context) error { a.tasks.CloseRestarts(); return nil }},
		{name: "cancel the diff explanations", run: func(context.Context) error { a.tasks.CloseExplanations(); return nil }},
		{name: "cancel the btw forks", run: func(context.Context) error { a.tasks.CloseBtw(); return nil }},
		{name: "stop the summary generation", run: func(context.Context) error {
			a.summaries.Shutdown()
			return nil
		}},
		{name: "stop the agents", run: func(ctx context.Context) error { a.tasks.StopAgents(ctx); return nil }},
		{name: "wait for the merge notifications", run: func(ctx context.Context) error { return a.codeHosting.WaitMergeNotifications(ctx) }},
		{name: "wait for the worktree removals", run: func(ctx context.Context) error { a.tasks.WaitWorktreeCleanup(ctx); return nil }},
		{name: "persist the agent events", run: func(context.Context) error { a.tasks.FlushEvents(); return nil }},
		{name: "close the agent event queue", run: func(context.Context) error { a.tasks.ShutdownEvents(); return nil }},
		{name: "free the transcription model", run: a.transcription.Shutdown},
		{name: "stop the symbol index", run: func(context.Context) error { a.projectTree.CloseSymbols(); return nil }},
		{name: "close the cloud sign-ins", run: func(context.Context) error { return a.cloudAccounts.Close() }},
		{name: "shutdown terminals", run: a.terminal.Shutdown},
		{name: "stop the CLI sign-ins", run: func(context.Context) error {
			if a.cliLogins != nil {
				a.cliLogins.Close()
			}
			return nil
		}},
	}
}

// ShutdownBudget is the global upper bound the caller gives Shutdown: every step may use its whole budget and there
// is still slack for the last one, so a run of slow steps never cuts the terminals short.
func (a *App) ShutdownBudget() time.Duration {
	return time.Duration(len(a.shutdownSteps()))*shutdownStepTimeout + shutdownSlack
}

// Router builds the HTTP router. Middlewares run in the order of the Rust server: the cross-site
// guard and the access check wrap everything, including the login route and the static assets.
func (a *App) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(prefsinbound.RejectCrossSiteWrites, prefsinbound.RequireAccess(a.guard))
	r.Use(
		middleware.RequestID,
		web.RequestLog(a.logger),
		web.Recover(a.logger),
		// The task forms carry files up to the bound of their parser; every other route keeps the default limit.
		web.BodyLimitFor(web.DefaultBodyBytes, tasksinbound.TaskAttachmentBodyLimit()),
		// The sync runs first: it rewrites the Cookie header from the stored language, and Locale
		// must read that header to build the request language state.
		prefsinbound.SyncLanguageCookie(a.logger, a.prefs.GetLanguage, a.prefs.SaveLanguage),
		web.Locale,
		// The saved look reaches the document through the context; the shell reads it while it renders.
		prefsinbound.AppearanceSource(a.logger, a.prefs.GetAppearance),
	)
	r.Handle("/static/*", web.StaticHandler(a.staticDir))
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r.Handle(prefsinbound.LoginPath, prefsinbound.AccessRouter(a.guard))
	r.Post(components.MarkdownPreviewPath, web.MarkdownPreview)
	a.dock.Routes(r)
	for _, module := range a.modules {
		module.Routes(r)
	}
	a.relatedFiles.Mount(r)
	// Every other GET is a page visit: the shell loads, and dock.js opens the path as a tab.
	r.Get("/", a.page)
	r.NotFound(a.page)
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			a.page(w, r)
			return
		}
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
	})
	return r
}

// page renders the shell document. Pages are fragments the dock loads; the shell only hosts them.
//
//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
func (a *App) page(w http.ResponseWriter, r *http.Request) {
	web.Render(w, r, http.StatusOK, shellPage(a.tasks.Sidebar(r.Context()), a.version))
}

// settingsSections are the sections of the settings screen, in display order.
func settingsSections(settings *agentsettingsdi.Module, tasks *tasksdi.Module, codeHosting *codehostingdi.Module, jira *jiradi.Module, home *datahomedi.Module, logs *logsdi.Module, engram *engramdi.Module, relay *relaydi.Module, cloud *cloudaccountsdi.Module) []agentsettingspages.SettingsSection {
	return []agentsettingspages.SettingsSection{
		inGroup(agentsettingspages.GroupGeneral, agentsettingspages.SettingsSection{
			ID:    "language",
			Label: msgSettingsLang.T,
			Content: func(ctx context.Context) templ.Component {
				return prefspages.LanguageSection(i18n.StateFrom(ctx).Locale)
			},
		}),
		inGroup(agentsettingspages.GroupGeneral, agentsettingspages.SettingsSection{
			ID:    "appearance",
			Label: msgSettingsAppearance.T,
			Content: func(ctx context.Context) templ.Component {
				return prefspages.AppearanceSection(prefsstate.SavedAppearance(ctx))
			},
		}),
		inGroup(agentsettingspages.GroupGeneral, withAgentModeCard(withAgentRuntimeCard(agentsettingspages.SettingsSection{
			ID:    "terminal",
			Label: msgSettingsTerminal.T,
			Content: func(context.Context) templ.Component {
				return prefspages.TerminalSection()
			},
		}, settings))),
		inGroup(agentsettingspages.GroupIntegrations, agentsettingspages.SettingsSection{
			ID:      "jira",
			Label:   func(context.Context) string { return "Jira" },
			Content: jira.SettingsContent(),
		}),
		inGroup(agentsettingspages.GroupIntegrations, agentsettingspages.SettingsSection{
			ID:      "gitlab",
			Label:   func(context.Context) string { return "GitLab" },
			Content: codeHosting.SettingsContent(codehostingmodels.GitLab),
		}),
		inGroup(agentsettingspages.GroupIntegrations, agentsettingspages.SettingsSection{
			ID:      "github",
			Label:   func(context.Context) string { return "GitHub" },
			Content: codeHosting.SettingsContent(codehostingmodels.GitHub),
		}),
		inGroup(agentsettingspages.GroupIntegrations, agentsettingspages.SettingsSection{
			ID:      "cloud-accounts",
			Label:   msgSettingsCloud.T,
			Content: cloud.SettingsContent(),
		}),
		inGroup(agentsettingspages.GroupIntegrations, agentsettingspages.SettingsSection{
			ID:      "engram",
			Label:   msgSettingsEngram.T,
			Content: engram.SettingsContent(),
		}),
		inGroup(agentsettingspages.GroupIntegrations, agentsettingspages.SettingsSection{
			ID:      "relay",
			Label:   msgSettingsRelay.T,
			Content: relay.SettingsContent(),
		}),
		inGroup(agentsettingspages.GroupAdvanced, withLogsCard(withHomeCard(withPruneCard(settings.ResourcesSection(msgResources.T), tasks), home), logs)),
		inGroup(agentsettingspages.GroupAdvanced, agentsettingspages.SettingsSection{
			ID:    "network",
			Label: msgSettingsNet.T,
			Content: func(context.Context) templ.Component {
				return prefspages.NetworkSection()
			},
		}),
	}
}

// inGroup assigns a section to a group of the settings screen.
func inGroup(group string, section agentsettingspages.SettingsSection) agentsettingspages.SettingsSection {
	section.Group = group
	return section
}

// Dock paths of the migrated screens. The modules own the same paths for their tabs.
const (
	workspacesPath  = "/workspaces"
	agentsFilesPath = "/agents-files"
	jiraPath        = "/jira"
	terminalsPath   = "/terminals"
)

// navEntry is a top-level destination of the sidebar and of the "+" launcher. Only migrated screens
// are listed; the others are reachable by address and show the not-migrated pane.
type navEntry struct {
	Href  string
	Icon  string
	Title func(ctx context.Context) string
	// Group is where the sidebar shows the entry: an accordion of navAccordions, or loose (navTop above
	// the accordions, navBottom below). Every entry must name one (a test checks that each is rendered).
	Group navGroup
}

// navGroup is the sidebar section of an entry.
type navGroup string

const (
	navTop           navGroup = "top"
	navProjects      navGroup = "projects"
	navDocumentation navGroup = "documentation"
	navSystem        navGroup = "system"
	navBottom        navGroup = "bottom"
)

// navAccordions are the collapsible groups of the sidebar, in display order.
var navAccordions = []navGroup{navProjects, navDocumentation, navSystem}

// navEntriesOf returns the entries of one group, in display order.
func navEntriesOf(group navGroup) []navEntry {
	entries := make([]navEntry, 0, len(navEntries))
	for _, entry := range navEntries {
		if entry.Group == group {
			entries = append(entries, entry)
		}
	}
	return entries
}

// navEntries are the migrated top-level destinations, in display order.
var navEntries = []navEntry{
	{Href: "/", Icon: "▦", Title: func(ctx context.Context) string { return taskscomponents.BoardTitle(ctx, "") }, Group: navTop},
	{Href: botsstate.BotsPath, Icon: "✦", Title: botscomponents.BotsTabTitle, Group: navTop},
	{Href: workspacesPath, Icon: "▤", Title: workspacespages.ListTitle, Group: navProjects},
	{Href: agentsFilesPath, Icon: "§", Title: agentsfilespages.TabTitle.T, Group: navProjects},
	{Href: jiraPath, Icon: "◈", Title: func(context.Context) string { return "Jira" }, Group: navDocumentation},
	{Href: summariesstate.PagePath, Icon: "≡", Title: summariespages.Title, Group: navDocumentation},
	{Href: botsstate.PermissionsPath, Icon: "⚑", Title: botscomponents.PermissionsTabTitle, Group: navSystem},
	{Href: taskhooksstate.ScreenPath, Icon: "⚓", Title: taskhookscomponents.TabTitle, Group: navSystem},
	{Href: terminalsPath, Icon: "❯", Title: terminalpages.TerminalsTitle, Group: navSystem},
	{Href: agentsettingspages.SettingsPath, Icon: "⚙", Title: agentsettingspages.SettingsTitle, Group: navBottom},
}

// notMigratedRoutes are the screens that still belong to the Rust version. They keep their addresses
// (so a bookmark opens a tab) and explain the state instead of a 404.
func notMigratedRoutes() []dock.Route {
	return []dock.Route{
		notMigratedRoute("/tasks/{rest...}", "●", msgTitleTasks),
	}
}

func notMigratedRoute(pattern string, icon string, title i18n.Msg) dock.Route {
	return dock.Route{
		Pattern: pattern,
		Icon:    icon,
		Title: func(ctx context.Context, _ dock.Params) string {
			return title.T(ctx)
		},
		Render: func(context.Context, dock.Params) templ.Component {
			return notMigratedPane()
		},
	}
}

// emptyGroup is the body of a group without tabs.
func emptyGroup() templ.Component {
	return emptyGroupBody()
}

// withPruneCard adds the card that switches the deletion of old merged tasks below the content of the resources section.
func withPruneCard(section agentsettingspages.SettingsSection, tasks *tasksdi.Module) agentsettingspages.SettingsSection {
	limits := section.Content
	section.Content = func(ctx context.Context) templ.Component {
		return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
			if err := limits(ctx).Render(ctx, w); err != nil {
				return err //nolint:wrapcheck // The render error passes through to the caller of the component.
			}
			return tasks.PruneSetting.Card(ctx).Render(ctx, w)
		})
	}
	return section
}

// withAgentRuntimeCard adds the agent card (selector and rescan) below the content of the section.
func withAgentRuntimeCard(section agentsettingspages.SettingsSection, agents *agentsettingsdi.Module) agentsettingspages.SettingsSection {
	content := section.Content
	section.Content = func(ctx context.Context) templ.Component {
		return templ.ComponentFunc(func(renderCtx context.Context, w io.Writer) error {
			if err := content(ctx).Render(renderCtx, w); err != nil {
				return err //nolint:wrapcheck // The render error passes through to the caller of the component.
			}
			return agents.RuntimeCard(renderCtx).Render(renderCtx, w)
		})
	}
	return section
}

// withAgentModeCard adds the default agent mode card below the content of the section.
func withAgentModeCard(section agentsettingspages.SettingsSection) agentsettingspages.SettingsSection {
	content := section.Content
	section.Content = func(ctx context.Context) templ.Component {
		return templ.ComponentFunc(func(renderCtx context.Context, w io.Writer) error {
			if err := content(ctx).Render(renderCtx, w); err != nil {
				return err //nolint:wrapcheck // The render error passes through to the caller of the component.
			}
			return prefspages.DefaultAgentModeSection().Render(renderCtx, w)
		})
	}
	return section
}

// withHomeCard adds the data folder card above the content of the resources section, so it comes
// before the resource limits card.
func withHomeCard(section agentsettingspages.SettingsSection, home *datahomedi.Module) agentsettingspages.SettingsSection {
	content := section.Content
	section.Content = func(ctx context.Context) templ.Component {
		return templ.ComponentFunc(func(renderCtx context.Context, w io.Writer) error {
			if err := home.Card(renderCtx).Render(renderCtx, w); err != nil {
				return err //nolint:wrapcheck // The render error passes through to the caller of the component.
			}
			return content(ctx).Render(renderCtx, w)
		})
	}
	return section
}

// withLogsCard adds the log card below the content of the resources section.
func withLogsCard(section agentsettingspages.SettingsSection, logs *logsdi.Module) agentsettingspages.SettingsSection {
	content := section.Content
	section.Content = func(ctx context.Context) templ.Component {
		return templ.ComponentFunc(func(renderCtx context.Context, w io.Writer) error {
			if err := content(ctx).Render(renderCtx, w); err != nil {
				return err //nolint:wrapcheck // The render error passes through to the caller of the component.
			}
			return logs.Card(renderCtx).Render(renderCtx, w)
		})
	}
	return section
}

// dataHomeActiveTasks tells the data_home module whether a task is starting, running or finishing: the
// data folder cannot move while one is. It reads the unfinished tasks of the tasks module.
type dataHomeActiveTasks struct {
	list func(ctx context.Context, workspaceID *string) ([]tasksmodels.Task, error)
}

var _ datahomeoutbound.ActiveTasksPort = (*dataHomeActiveTasks)(nil)

// HasActive reports whether an unfinished task is starting, running or finishing.
func (a *dataHomeActiveTasks) HasActive(ctx context.Context) (bool, error) {
	tasks, err := a.list(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("list the tasks: %w", err)
	}
	for _, task := range tasks {
		switch task.Status {
		case tasksmodels.StatusStarting, tasksmodels.StatusRunning, tasksmodels.StatusFinishing:
			return true, nil
		default:
		}
	}
	return false, nil
}

// terminalTaskTargets resolves a task for its terminal, as taskTargets does, and adds the folder of a task that runs on an
// irelay node: its worktree relative to the worktrees folder of this PC, which is the folder the node holds it in.
func terminalTaskTargets(resolve terminalresolver.TaskResolver, read func(context.Context, tasksmodels.TaskID) (tasksmodels.Task, error), worktreesDir string) terminalresolver.TaskResolver {
	return func(ctx context.Context, id uuid.UUID) (*terminalmodels.TaskTarget, error) {
		target, err := resolve(ctx, id)
		if err != nil || target == nil || target.NodeID == "" {
			return target, err
		}
		task, err := read(ctx, tasksmodels.TaskIDFromUUID(id))
		if err != nil {
			return nil, fmt.Errorf("find the worktree of the task: %w", err)
		}
		folder, err := terminalresolver.NodeFolder(worktreesDir, task.WorktreePath)
		if err != nil {
			return nil, fmt.Errorf("find the folder of the task on its node: %w", err)
		}
		target.NodePath = folder
		return target, nil
	}
}

// terminalNodeEndpoints gives the terminal module the address and the pinned fingerprint of an irelay node, through the
// relay_nodes use case. A node that does not exist is not found; a disabled node is found with Enabled false, and the
// terminal module refuses it. A nil use case finds no node. The terminal module never imports the relay module.
type terminalNodeEndpoints struct {
	get *relayapp.GetNode
}

var _ terminaloutbound.NodeEndpoints = (*terminalNodeEndpoints)(nil)

// Lookup reads the node with the identifier.
func (e *terminalNodeEndpoints) Lookup(ctx context.Context, id string) (terminaloutbound.NodeEndpoint, bool, error) {
	if e.get == nil {
		return terminaloutbound.NodeEndpoint{}, false, nil
	}
	node, err := e.get.Execute(ctx, id)
	if errors.Is(err, relayerrors.ErrNotFound) {
		return terminaloutbound.NodeEndpoint{}, false, nil
	}
	if err != nil {
		return terminaloutbound.NodeEndpoint{}, false, fmt.Errorf("read the relay node: %w", err)
	}
	return terminaloutbound.NodeEndpoint{
		ID:          node.ID(),
		Name:        node.Name(),
		Address:     node.Address(),
		Fingerprint: node.Fingerprint(),
		Enabled:     node.Enabled(),
	}, true, nil
}
