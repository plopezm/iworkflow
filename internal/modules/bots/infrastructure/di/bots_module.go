// Package di composes the bots module with constructor injection.
package di

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"iworkflow/internal/core/clilogin"
	"iworkflow/internal/core/folderpicker"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/cronparser"
	mcpclient "iworkflow/internal/modules/bots/infrastructure/adapters/outbound/mcp"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
	"iworkflow/internal/modules/bots/infrastructure/background"
)

// botsFolder is the folder, under the data folder, that holds one memory file per bot.
const botsFolder = "bots"

// searchFolder is the folder, under the data folder, of the managed search instance.
const searchFolder = "searxng"

// Explicit timeouts of the outgoing calls to model providers. Reasoning can be slow, so the whole call allows minutes.
const (
	providerCallTimeout   = 3 * time.Minute
	providerHeaderTimeout = 2 * time.Minute
	providerDialTimeout   = 10 * time.Second
)

// Module exposes the use cases of the module. The HTTP handlers are added with the screens.
type Module struct {
	ListBots      *application.ListBots
	GetBot        *application.GetBot
	CreateBot     *application.CreateBot
	UpdateBot     *application.UpdateBot
	DeleteBot     *application.DeleteBot
	ListProviders *application.ListProviders
	// ListProviderModels lists the models of a provider for the bot form's model selects; CachedProviderModels reads the ones at
	// hand, for the form to show at once.
	ListProviderModels   *application.ListProviderModels
	CachedProviderModels *application.CachedProviderModels
	CreateProvider       *application.CreateProvider
	UpdateProvider       *application.UpdateProvider
	DeleteProvider       *application.DeleteProvider
	SaveMemory           *application.SaveMemory
	UpdateMemory         *application.UpdateMemory
	DeleteMemory         *application.DeleteMemory
	ListMemories         *application.ListMemories
	SearchMemory         *application.SearchMemory
	RecordMessage        *application.RecordMessage
	SearchSessions       *application.SearchSessions
	Schedules            application.ScheduleUseCases
	Notify               *application.Notify
	ListNotifies         *application.ListNotifications
	// Scheduler runs the schedules; Run starts it. It is not started by NewModule.
	Scheduler   *application.Scheduler
	ListSkills  *application.ListSkills
	GetSkill    *application.GetSkill
	CreateSkill *application.CreateSkill
	UpdateSkill *application.UpdateSkill
	DeleteSkill *application.DeleteSkill
	// ListChanges and RevertChange expose the bot's history of changes to its memory and skills, and the undo of one.
	ListChanges  *application.ListChanges
	RevertChange *application.RevertChange
	RunBot       *application.RunBot
	// LocalSearch is the managed search instance; Run drives it. SetLocalSearch and the two dialog uses cases store its answer.
	LocalSearch         *application.LocalSearch
	SetLocalSearch      *application.SetLocalSearch
	GetSearchConsent    *application.GetLocalSearchConsent
	ChooseSearchConsent *application.ChooseLocalSearch
	// Chats runs the answers of the chat screen: each send starts a turn that Run owns.
	Chats *application.ChatTurns
	// The permissions screen: the requests and grants, the user's decisions and revocations.
	ListPermissions  *application.ListPermissions
	DecidePermission *application.DecidePermission
	RevokePermission *application.RevokePermission
	// ToolGate runs the bot tool actions that write outside the profile, only when the user allows them.
	ToolGate *application.ToolGate
	// Workspaces are the registered workspaces each bot may see, read-only or writable, as the user assigned them.
	Workspaces *application.WorkspaceAccess
	// The web search configuration and the network exceptions of each bot.
	GetWebSearch         *application.GetWebSearch
	SaveWebSearch        *application.SaveWebSearch
	DeleteWebSearch      *application.DeleteWebSearch
	ListFetchExceptions  *application.ListFetchExceptions
	AddFetchException    *application.AddFetchException
	DeleteFetchException *application.DeleteFetchException
	// The MCP servers of each bot: the screen's use cases. A server's tools are integrations of the bot (see integrations).
	ListMCPServers  *application.ListMCPServers
	AddMCPServer    *application.AddMCPServer
	EditMCPServer   *application.EditMCPServer
	RemoveMCPServer *application.RemoveMCPServer
	TestMCPServer   *application.TestMCPServer
	MarkMCPTools    *application.MarkMCPTools
	// The CLI sign-in of the subscription providers: the status, the start on save, the cancel and the pasted code.
	SubscriptionStatus      *application.SubscriptionStatus
	EnsureSubscriptionLogin *application.EnsureSubscriptionLogin
	StartSubscriptionLogin  *application.StartSubscriptionLogin
	CancelSubscriptionLogin *application.CancelSubscriptionLogin
	SubmitSubscriptionCode  *application.SubmitSubscriptionCode
	handlers                *inbound.Handlers
	// folderPicker is the picker of the assigned directory; nil when no folder browser was given (see WithFolderBrowser).
	folderPicker *folderpicker.Handler
	// serverBrowser lists and creates the folders of the server, for the pickers of a bot (see WithFolderBrowser). botFolderCheck is the
	// bot's folder check: the knowledge picker judges a folder it creates with it, as the directory picker does.
	serverBrowser  folderpicker.Browser
	botFolderCheck func(ctx context.Context, path string) error
	// knowledgeJobs runs the background ingests of the knowledge sources; ListKnowledge lists the sources a bot keeps.
	knowledgeJobs *application.KnowledgeJobs
	ListKnowledge *application.ListKnowledge
	// modelCatalog lists the models of the providers; modelPreloader keeps those lists at hand, and Run drives it.
	modelCatalog   *api.ModelCatalog
	modelPreloader *background.ModelPreloader
}

// Run drives the module's background work until ctx ends: the schedules, the chat answers, the managed search instance, the
// preloading of the provider model lists and the knowledge ingests the app left unfinished. It owns the scheduler, the runs it
// starts, the chat's turns, the instance and the preloader: when ctx ends it cancels what is in progress and returns only after all
// of it has returned. Call it once, from the application's lifecycle.
func (m *Module) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	resumeErr := m.knowledgeJobs.Resume(ctx)
	chatDone := make(chan error, 1)
	go func() { chatDone <- m.Chats.Run(ctx) }()
	searchDone := make(chan error, 1)
	go func() { searchDone <- m.LocalSearch.Run(ctx) }()
	preloadDone := make(chan error, 1)
	go func() { preloadDone <- m.modelPreloader.Run(ctx) }()
	schedulesErr := m.Scheduler.Run(ctx)
	cancel()
	chatErr := <-chatDone
	searchErr := <-searchDone
	preloadErr := <-preloadDone
	var errs []error
	if resumeErr != nil {
		errs = append(errs, fmt.Errorf("resume knowledge ingests: %w", resumeErr))
	}
	if schedulesErr != nil {
		errs = append(errs, fmt.Errorf("run schedules: %w", schedulesErr))
	}
	if chatErr != nil {
		errs = append(errs, fmt.Errorf("run chat: %w", chatErr))
	}
	if searchErr != nil {
		errs = append(errs, fmt.Errorf("run local search: %w", searchErr))
	}
	if preloadErr != nil {
		errs = append(errs, fmt.Errorf("run model preloading: %w", preloadErr))
	}
	return errors.Join(errs...)
}

// CloseModelListings cancels the model listings in progress and waits until they have ended. The app calls it on shutdown, after
// the module's Run has returned.
func (m *Module) CloseModelListings() {
	if m != nil && m.modelCatalog != nil {
		m.modelCatalog.Close()
	}
}

// providerListings wraps the provider repository of the provider use cases: a provider that was saved or changed loses its
// listing at hand and is listed again in the background; a deleted one loses it too. The change is kept only when the write
// succeeds, so a refused write neither drops a listing nor asks one.
type providerListings struct {
	outbound.ProviderRepository
	catalog   *api.ModelCatalog
	preloader *background.ModelPreloader
}

// SaveProvider saves the provider, then drops its listing and asks it again.
func (r *providerListings) SaveProvider(ctx context.Context, provider models.Provider) error {
	if err := r.ProviderRepository.SaveProvider(ctx, provider); err != nil {
		return err //nolint:wrapcheck // the use case wraps it with its own context
	}
	r.changed(provider.ID())
	return nil
}

// UpdateProvider updates the provider, then drops its listing and asks it again.
func (r *providerListings) UpdateProvider(ctx context.Context, provider models.Provider) error {
	if err := r.ProviderRepository.UpdateProvider(ctx, provider); err != nil {
		return err //nolint:wrapcheck // the use case wraps it with its own context
	}
	r.changed(provider.ID())
	return nil
}

// DeleteProvider deletes the provider and drops its listing; there is nothing to list again.
func (r *providerListings) DeleteProvider(ctx context.Context, id string) error {
	if err := r.ProviderRepository.DeleteProvider(ctx, id); err != nil {
		return err //nolint:wrapcheck // the use case wraps it with its own context
	}
	r.catalog.Invalidate(id)
	return nil
}

// changed drops the listing of a provider that changed and asks for it again, in the background.
func (r *providerListings) changed(id string) {
	r.catalog.Invalidate(id)
	r.preloader.Request(id)
}

// lateRunner hands runs to the run use case. The scheduler and the tools that manage schedules are built before the run use
// case, which needs the tools; NewModule sets the target once everything exists, before any run can start.
type lateRunner struct{ target *application.RunBot }

// Execute runs the turn on the run use case.
func (r *lateRunner) Execute(ctx context.Context, input application.RunInput) (application.RunResult, error) {
	result, err := r.target.Execute(ctx, input)
	if err != nil {
		return result, fmt.Errorf("run turn: %w", err)
	}
	return result, nil
}

type uuidGenerator struct{}

func (uuidGenerator) NewID() string { return uuid.NewString() }

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// After waits for the duration on the system clock.
func (systemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// NewProviderClient returns the HTTP client of the model providers: explicit timeouts on the whole call, the response
// headers and the connection. Callers that need another one pass it to NewModule.
//
// The no-redirect guarantee of api.NewTransport holds for the client's redirect policy only. An injected Transport (any
// http.RoundTripper) that follows redirects by itself defeats it. This default Transport is a plain *http.Transport,
// which never follows a redirect, so the guarantee holds for it.
func NewProviderClient() *http.Client {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: providerDialTimeout}).DialContext,
		TLSHandshakeTimeout:   providerDialTimeout,
		ResponseHeaderTimeout: providerHeaderTimeout,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{Timeout: providerCallTimeout, Transport: transport}
}

// NewModule builds the repository on the main database, the per-bot memory files under <dataDir>/bots, the adapters
// of the model providers and the use cases. dataDir must be an absolute path (the IWF_HOME data folder). A nil client
// gets NewProviderClient. A client with its own Transport must not follow redirects by itself (see NewProviderClient).
// The options configure web search and the web_fetch exceptions; without them the web tools run with no search and no
// exception (see ModuleOption).
func NewModule(db *sql.DB, dataDir string, client *http.Client, opts ...ModuleOption) (*Module, error) {
	// The data folder is judged as an absolute path: a relative one would never be inside a workspace's absolute path, so the
	// policy would refuse every workspace.
	absolute, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("data folder: %w", err)
	}
	dataDir = absolute
	stores, err := persistence.NewMemoryStores(filepath.Join(dataDir, botsFolder))
	if err != nil {
		return nil, fmt.Errorf("bot memory stores: %w", err)
	}
	if client == nil {
		client = NewProviderClient()
	}
	repository := persistence.NewRepository(db)
	transport := api.NewTransport(client, nil)
	settings := newModuleSettings(opts)
	chat := api.NewChatModels(repository, transport, api.WithClaudeCode(settings.claude))
	// The sign-in runner is the composition root's when it passes one, so its shutdown ends the logins too.
	logins := settings.logins
	if logins == nil {
		logins = clilogin.NewRunner()
	}
	subscriptionLogins := api.NewSubscriptionLogins(logins)
	embedders := api.NewEmbedders(repository, transport)
	ids := uuidGenerator{}
	memory := application.MemoryDeps{
		Bots: repository, Stores: stores, Embedders: embedders, Clock: systemClock{}, IDs: ids,
		Chunking: models.DefaultChunkOptions(),
	}
	// The workspaces the user assigned to a bot are the guard's extra roots, reached by the file tools and listed in the prompt.
	// They are read through their ids on every use, so a moved or deleted workspace follows or grants nothing. Commands never
	// reach them.
	policy, err := workspacePolicy(dataDir)
	if err != nil {
		return nil, fmt.Errorf("bot workspaces: %w", err)
	}
	folders, err := newBotFolders(dataDir)
	if err != nil {
		return nil, fmt.Errorf("bot directories: %w", err)
	}
	roots := tools.NewBotRoots(repository, folders.data)
	workspaces := application.NewWorkspaceAccess(application.WorkspaceAccessDeps{
		Access: persistence.NewWorkspaceAccess(db), Catalog: settings.workspaces, Policy: policy,
	})
	extraRoots := tools.NewBotExtraRoots(workspaces)
	guardian, auditor, permissionStore, err := newGuard(db, roots, extraRoots, folders.data)
	if err != nil {
		return nil, fmt.Errorf("bot guard: %w", err)
	}
	// The knowledge sources read files with the same roots, but a path outside them is refused, never asked (see newIngestGuard).
	ingestGuard, err := newIngestGuard(permissionStore, roots, extraRoots, auditor, folders.data)
	if err != nil {
		return nil, fmt.Errorf("bot knowledge guard: %w", err)
	}
	executor, err := newCommandExecutor(guardian, auditor)
	if err != nil {
		return nil, fmt.Errorf("bot executor: %w", err)
	}
	fileAndShellTools, err := tools.NewBotTools(guardian, executor, roots)
	if err != nil {
		return nil, fmt.Errorf("bot file and shell tools: %w", err)
	}
	// The saved web settings are read on every call, so the screens apply a change without a restart. A static search
	// option (WithSearch) replaces them; the exceptions source defaults to the saved list.
	webSettings := persistence.NewWebSettings(db)
	consent := persistence.NewSearchConsent(db)
	localSearch := newLocalSearch(settings, dataDir, repository, webSettings, consent)
	search, exceptions, err := newWebSources(settings, webSettings, localSearch)
	if err != nil {
		return nil, err
	}
	// The web state of the conversations (what they read and the addresses they have seen) is shared by the web tools and
	// http_request, so both gate a request the same way.
	webState := application.NewWebState(memory)
	web, err := tools.NewWebTools(tools.WebConfig{Exceptions: exceptions, Search: search, Guard: guardian, State: webState})
	if err != nil {
		return nil, fmt.Errorf("bot web tools: %w", err)
	}
	skills := application.SkillDeps{Memory: memory, Paths: tools.ScriptPolicy{}, Schedules: repository}
	scriptRunner, err := tools.NewScriptRunner(executor)
	if err != nil {
		return nil, fmt.Errorf("bot script runner: %w", err)
	}
	skillTools, err := tools.NewSkillTools(tools.SkillToolDeps{
		List: application.NewListSkills(skills), Get: application.NewGetSkill(skills), Roots: roots,
		Runner: scriptRunner,
	})
	if err != nil {
		return nil, fmt.Errorf("bot skill tools: %w", err)
	}
	// The scheduler runs a bot's schedules through the run use case, which needs the tools; the tools that manage schedules
	// need the scheduler. The run use case is therefore set on the late runner once it exists.
	runner := &lateRunner{}
	getSkill := application.NewGetSkill(skills)
	scheduler := application.NewScheduler(application.SchedulerDeps{
		Schedules: repository, Bots: repository, Skills: getSkill, Runner: runner, Cron: cronparser.New(),
		Clock: systemClock{}, IDs: ids,
	})
	scheduleUses := application.NewScheduleUseCases(application.ScheduleDeps{
		Schedules: repository, Bots: repository, Skills: getSkill, Cron: cronparser.New(), Clock: systemClock{}, IDs: ids,
		Scheduler: scheduler,
	})
	notifyDeps := application.NotifyDeps{Notifications: repository, Bots: repository, Clock: systemClock{}, IDs: ids}
	notify := application.NewNotify(notifyDeps)
	httpTools, err := tools.NewHTTPTools(tools.HTTPConfig{
		Exceptions: exceptions, Guard: guardian, State: webState,
	})
	if err != nil {
		return nil, fmt.Errorf("bot http tools: %w", err)
	}
	cronTools, err := tools.NewCronJobTools(scheduleUses, webState)
	if err != nil {
		return nil, fmt.Errorf("bot cronjob tools: %w", err)
	}
	// The tool actions that write outside the profile pass the same guard and permission book; a pending one is announced with
	// the notifications, so an unattended run surfaces it. The gate is built before the tools that use it.
	toolApprovals, err := persistence.NewToolApprovalBook(permissionStore, guardian)
	if err != nil {
		return nil, fmt.Errorf("bot tool approvals: %w", err)
	}
	toolGate := application.NewToolGate(toolApprovals, notify)
	// The integrations are registered by the composition root; the tool runs their reads at once and their writes through the gate.
	integrations, err := application.NewIntegrations(toolGate, settings.integrations...)
	if err != nil {
		return nil, fmt.Errorf("bot integrations: %w", err)
	}
	// Each enabled MCP server of a bot is one more integration of that bot, discovered on every call. A local server runs in the
	// bot's verified directory; a remote one is refused at the app's own addresses.
	mcpServers := persistence.NewMCPServers(db)
	mcpClient := mcpclient.NewClient(settings.appAddrs...)
	mcpLocate := newMCPLocator(folders.data, roots, workspaces)
	mcpDeps := application.MCPServerDeps{Servers: mcpServers, Client: mcpClient, Locate: mcpLocate, IDs: ids}
	own := append([]outbound.BotIntegrations{application.NewMCPIntegrations(mcpServers, mcpClient, mcpLocate)}, settings.sources...)
	integrations = integrations.WithBotIntegrations(application.NewBotSources(own...))
	integrationTools, err := tools.NewIntegrationTools(integrations)
	if err != nil {
		return nil, fmt.Errorf("bot integrations tool: %w", err)
	}
	// The workspaces and tasks tools are offered only when the composition root gave their ports (see WithTasks).
	controlTools, err := controlToolProviders(settings, toolGate, policy)
	if err != nil {
		return nil, fmt.Errorf("bot control tools: %w", err)
	}
	// The knowledge tool stores texts, web pages, files, folders, issues and pull requests as the bot's sources. A page goes through
	// the same guarded fetch as web_fetch; a file or a folder through the guard that refuses outside paths; an issue or a pull
	// request through the integrations' read actions.
	knowledgeUses := application.NewKnowledgeUses(memory.By(models.ActorBot))
	knowledgeReach := tools.KnowledgeReach{Guard: ingestGuard, Roots: roots, Integrations: integrations}
	knowledge, err := tools.NewKnowledgeTools(
		tools.WebConfig{Exceptions: exceptions, Guard: guardian, State: webState},
		knowledgeUses,
		knowledgeReach,
	)
	if err != nil {
		return nil, fmt.Errorf("bot knowledge tools: %w", err)
	}
	providers := []application.ToolProviderFunc{
		application.NewMemoryTools(memory), application.NewSessionTools(memory), fileAndShellTools, web, skillTools,
		application.NewSkillManageTools(skills),
		cronTools, tools.NewNotifyTools(notify), httpTools, integrationTools, knowledge,
		application.NewKnowledgeSearchTools(memory),
	}
	registry := application.NewToolRegistry(append(providers, controlTools...)...)
	runBot := application.NewRunBot(application.RunDeps{
		Bots: repository, Chat: chat, Tools: registry, Memory: memory, Workspaces: tools.NewBotWorkspaceGrants(workspaces, roots),
	})
	runner.target = runBot
	permissions, err := persistence.NewPermissionBook(permissionStore, guardian)
	if err != nil {
		return nil, fmt.Errorf("bot permissions: %w", err)
	}
	chats := application.NewChatTurns(application.ChatDeps{
		Bots: repository, Memory: memory, Runner: runBot, Permissions: permissions,
	})
	exceptionVetter := tools.NewExceptionVetter()
	catalog := api.NewModelCatalog(transport, "")
	preloader := background.NewModelPreloader(repository, catalog, settings.logger)
	providerWrites := &providerListings{ProviderRepository: repository, catalog: catalog, preloader: preloader}
	m := &Module{
		modelCatalog:         catalog,
		modelPreloader:       preloader,
		ListBots:             application.NewListBots(repository),
		GetBot:               application.NewGetBot(repository),
		CreateBot:            application.NewCreateBot(repository, repository, ids, folders),
		UpdateBot:            application.NewUpdateBot(repository, repository, folders),
		DeleteBot:            application.NewDeleteBot(repository, stores, scheduler, chats),
		ListProviders:        application.NewListProviders(repository),
		ListProviderModels:   application.NewListProviderModels(repository, catalog),
		CachedProviderModels: application.NewCachedProviderModels(repository, catalog),
		CreateProvider:       application.NewCreateProvider(providerWrites, ids),
		UpdateProvider:       application.NewUpdateProvider(providerWrites, repository),
		DeleteProvider:       application.NewDeleteProvider(providerWrites),
		SaveMemory:           application.NewSaveMemory(memory),
		UpdateMemory:         application.NewUpdateMemory(memory),
		DeleteMemory:         application.NewDeleteMemory(memory),
		ListMemories:         application.NewListMemories(memory),
		SearchMemory:         application.NewSearchMemory(memory),
		RecordMessage:        application.NewRecordMessage(memory),
		SearchSessions:       application.NewSearchSessions(memory),
		Schedules:            scheduleUses,
		Notify:               notify,
		ListNotifies:         application.NewListNotifications(notifyDeps),
		Scheduler:            scheduler,
		ListSkills:           application.NewListSkills(skills),
		GetSkill:             application.NewGetSkill(skills),
		CreateSkill:          application.NewCreateSkill(skills),
		UpdateSkill:          application.NewUpdateSkill(skills),
		DeleteSkill:          application.NewDeleteSkill(skills),
		ListChanges:          application.NewListChanges(memory),
		RevertChange:         application.NewRevertChange(memory),
		RunBot:               runBot,
		LocalSearch:          localSearch,
		SetLocalSearch:       application.NewSetLocalSearch(consent, localSearch),
		GetSearchConsent:     application.NewGetLocalSearchConsent(consent),
		ChooseSearchConsent:  application.NewChooseLocalSearch(consent),
		Chats:                chats,

		ListPermissions:      application.NewListPermissions(permissions, repository),
		DecidePermission:     application.NewDecidePermission(permissions),
		RevokePermission:     application.NewRevokePermission(permissions),
		ToolGate:             toolGate,
		Workspaces:           workspaces,
		GetWebSearch:         application.NewGetWebSearch(webSettings),
		SaveWebSearch:        application.NewSaveWebSearch(webSettings),
		DeleteWebSearch:      application.NewDeleteWebSearch(webSettings),
		ListFetchExceptions:  application.NewListFetchExceptions(webSettings),
		AddFetchException:    application.NewAddFetchException(webSettings, repository, exceptionVetter),
		DeleteFetchException: application.NewDeleteFetchException(webSettings, repository),

		ListMCPServers:  application.NewListMCPServers(mcpDeps),
		AddMCPServer:    application.NewAddMCPServer(mcpDeps),
		EditMCPServer:   application.NewEditMCPServer(mcpDeps),
		RemoveMCPServer: application.NewRemoveMCPServer(mcpDeps),
		TestMCPServer:   application.NewTestMCPServer(mcpDeps),
		MarkMCPTools:    application.NewMarkMCPTools(mcpDeps),

		SubscriptionStatus:      application.NewSubscriptionStatus(repository, subscriptionLogins),
		EnsureSubscriptionLogin: application.NewEnsureSubscriptionLogin(repository, subscriptionLogins),
		StartSubscriptionLogin:  application.NewStartSubscriptionLogin(repository, subscriptionLogins),
		CancelSubscriptionLogin: application.NewCancelSubscriptionLogin(repository, subscriptionLogins),
		SubmitSubscriptionCode:  application.NewSubmitSubscriptionCode(repository, subscriptionLogins),
	}
	m.folderPicker = newFolderPicker(settings.folderBrowser, folders)
	m.serverBrowser = settings.folderBrowser
	m.botFolderCheck = localizedFolderCheck(folders.Check)
	m.ListKnowledge = knowledgeUses.List
	// The background ingests of files and folders run on the lifetime of the app (see WithLifetime). They read through the same
	// reach as the knowledge tool, so a path the tool refuses is refused here too.
	// The pending ingests are kept in the database, so a restarted app resumes them (see Run).
	m.knowledgeJobs = application.NewKnowledgeJobs(knowledgeLifetime(settings.lifetime), tools.NewLocalSources(knowledgeReach), knowledgeUses).WithStore(repository)
	m.handlers = inbound.NewHandlers(inbound.UseCases{
		ListBots:             m.ListBots,
		ListKnowledge:        m.ListKnowledge,
		KnowledgeJobs:        m.knowledgeJobs,
		GetBot:               m.GetBot,
		CreateBot:            m.CreateBot,
		UpdateBot:            m.UpdateBot,
		DeleteBot:            m.DeleteBot,
		ListProviders:        m.ListProviders,
		ListProviderModels:   m.ListProviderModels,
		CachedProviderModels: m.CachedProviderModels,
		CreateProvider:       m.CreateProvider,
		UpdateProvider:       m.UpdateProvider,
		DeleteProvider:       m.DeleteProvider,
		ListMemories:         m.ListMemories,
		SaveMemory:           m.SaveMemory,
		UpdateMemory:         m.UpdateMemory,
		DeleteMemory:         m.DeleteMemory,
		ListSkills:           m.ListSkills,
		GetSkill:             m.GetSkill,
		CreateSkill:          m.CreateSkill,
		UpdateSkill:          m.UpdateSkill,
		DeleteSkill:          m.DeleteSkill,
		Schedules:            m.Schedules,
		ListChanges:          m.ListChanges,
		RevertChange:         m.RevertChange,
		Chats:                m.Chats,

		ListPermissions:      m.ListPermissions,
		DecidePermission:     m.DecidePermission,
		RevokePermission:     m.RevokePermission,
		Workspaces:           m.Workspaces,
		LocalSearch:          m.LocalSearch,
		SetLocalSearch:       m.SetLocalSearch,
		GetSearchConsent:     m.GetSearchConsent,
		ChooseSearchConsent:  m.ChooseSearchConsent,
		FirstRunGate:         settings.firstRunGate,
		Logger:               settings.logger,
		GetWebSearch:         m.GetWebSearch,
		SaveWebSearch:        m.SaveWebSearch,
		DeleteWebSearch:      m.DeleteWebSearch,
		ListFetchExceptions:  m.ListFetchExceptions,
		AddFetchException:    m.AddFetchException,
		DeleteFetchException: m.DeleteFetchException,
		ListMCPServers:       m.ListMCPServers,
		AddMCPServer:         m.AddMCPServer,
		EditMCPServer:        m.EditMCPServer,
		RemoveMCPServer:      m.RemoveMCPServer,
		TestMCPServer:        m.TestMCPServer,
		MarkMCPTools:         m.MarkMCPTools,

		SubscriptionStatus:      m.SubscriptionStatus,
		EnsureSubscriptionLogin: m.EnsureSubscriptionLogin,
		StartSubscriptionLogin:  m.StartSubscriptionLogin,
		CancelSubscriptionLogin: m.CancelSubscriptionLogin,
		SubmitSubscriptionCode:  m.SubmitSubscriptionCode,
	})
	return m, nil
}
