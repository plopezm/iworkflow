// Package di composes the agent settings module: it builds the adapters and the use cases with
// constructor injection. The composition root (internal/app) wires the use cases into the rest of
// the application.
package di

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/clilogin"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/modules/agent_settings/application"
	"iworkflow/internal/modules/agent_settings/domain/models"
	outbound "iworkflow/internal/modules/agent_settings/domain/ports/outbound"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/catalog"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/cli"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/git"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/agent_settings/infrastructure/adapters/outbound/profiles"
	"iworkflow/internal/modules/agent_settings/presentation/pages"
)

// Dependencies are the external inputs needed to build the module.
type Dependencies struct {
	// DB is the migrated SQLite database.
	DB *sql.DB
	// GentleShellBin, PiBin and CursorBin are the agent executables of each runtime.
	GentleShellBin string
	PiBin          string
	CursorBin      string
	ClaudeBin      string
	AgyBin         string
	// CodexBin is the Codex CLI executable: its models and its sign-in.
	CodexBin string
	// CLILogins runs the CLI sign-ins, shared with the bot providers, so one sign-in runs per CLI and the application ends it on
	// shutdown. Optional: nil gives the module a runner of its own.
	CLILogins *clilogin.Runner
	// GentlePiConfigHome holds gentle-pi's profiles.json.
	GentlePiConfigHome string
	// Notifier tells the open pages that the settings changed. Optional.
	Notifier outbound.ChangeNotifierPort
	// Logger reports the first-run agent prompt reads that fail. Optional: the default logger is used.
	Logger *slog.Logger
}

// Module exposes the use cases of the agent settings module.
type Module struct {
	GetAgentSettings    *application.GetAgentSettings
	ListModels          *application.ListModels
	ListProfiles        *application.ListProfiles
	ListRuntimes        *application.ListRuntimes
	ResolveRuntime      *application.ResolveRuntime
	UpdateAgentSettings *application.UpdateAgentSettings
	// PrepareLaunch is consumed by other modules (the tasks launch) through the composition root.
	PrepareLaunch *application.PrepareLaunch
	// IsAgentChosen tells whether an agent is stored; the mode prompt of the preferences module waits for it.
	IsAgentChosen *application.IsAgentChosen
	// ChooseAgent stores the agent picked in the first-run agent prompt.
	ChooseAgent  *application.ChooseAgent
	ModelCatalog outbound.ModelCatalogPort
	// RefreshModelCatalog stores the models of the installed agents; the background loop runs it and the bar's refresh
	// button runs it for the selected agent.
	RefreshModelCatalog *application.RefreshModelCatalog
	// GetModelCatalogStatus reads the stored state of the model list of a runtime (its last refresh error).
	GetModelCatalogStatus *application.GetModelCatalogStatus
	restoreRuntimes       *application.RestoreRuntimes
	// runtimeCatalog is the same object as ModelCatalog, kept as its concrete type for WarmRuntimes, which the
	// outbound port does not expose.
	runtimeCatalog *cli.AgentCLIModelCatalogAdapter

	handlers *inbound.Handlers
}

// Routes mounts the htmx fragments and the JSON API of the module. It implements web.Module.
func (m *Module) Routes(r chi.Router) {
	m.handlers.Mount(r)
}

// Tabs returns the dock routes of the settings screen. The composition root passes the sections in
// display order; the resources section comes from ResourcesSection.
func (m *Module) Tabs(sections []pages.SettingsSection) []dock.Route {
	return m.handlers.SettingsTabs(sections)
}

// ResourcesSection returns the resource limits section for the settings screen, labelled by label.
func (m *Module) ResourcesSection(label func(ctx context.Context) string) pages.SettingsSection {
	return m.handlers.ResourcesSection(label)
}

// RuntimeCard returns the agent card (selector and rescan of the installed agents) for the settings screen.
func (m *Module) RuntimeCard(ctx context.Context) templ.Component {
	return m.handlers.RuntimeCard(ctx)
}

// WarmRuntimes probes which runtimes are installed so the first screen that lists them finds the answer
// cached instead of waiting for a login shell per runtime. It returns when the runtimes with no earlier answer
// have been probed; the restored ones are probed again in the background.
func (m *Module) WarmRuntimes(ctx context.Context) {
	m.restoreRuntimes.Execute(ctx)
	m.runtimeCatalog.WarmInstalled(ctx)
}

// StopRuntimeProbes stops the background probes of the installed agents for shutdown: no probe starts afterwards, and it
// returns once the probes in flight have returned. The cached answers stay readable.
func (m *Module) StopRuntimeProbes() {
	m.runtimeCatalog.Close()
}

// NewModule builds the adapters and the use cases of the module.
func NewModule(deps Dependencies) *Module {
	repository := persistence.NewAgentSettingsRepositoryAdapter(deps.DB)
	bins := map[models.AgentRuntime]string{
		models.RuntimeGentleShell: deps.GentleShellBin,
		models.RuntimePi:          deps.PiBin,
		models.RuntimeClaude:      deps.ClaudeBin,
		models.RuntimeCursor:      deps.CursorBin,
		models.RuntimeAgy:         deps.AgyBin,
		models.RuntimeCodex:       deps.CodexBin,
	}
	// cliCatalog runs the agents: only the availability probes and the background refresh use it. The screens and the
	// use cases list models through snapshotCatalog, which reads what the refresh stored.
	cliCatalog := cli.NewAgentCLIModelCatalogAdapter(bins)
	snapshots := persistence.NewModelSnapshotRepositoryAdapter(deps.DB)
	snapshotCatalog := catalog.NewSnapshotModelCatalog(snapshots, bins, cliCatalog, models.RuntimeClaude)
	profileCatalog := profiles.NewProfilesFileCatalogAdapter(deps.GentlePiConfigHome)
	pin := git.NewProfilePinAdapter()
	getSettings := application.NewGetAgentSettings(repository)
	listModels := application.NewListModels(repository, snapshotCatalog)
	listProfiles := application.NewListProfiles(profileCatalog)
	listRuntimes := application.NewListRuntimes(cliCatalog)
	update := application.NewUpdateAgentSettings(repository, snapshotCatalog, profileCatalog)
	isAgentChosen := application.NewIsAgentChosen(repository)
	chooseAgent := application.NewChooseAgent(repository, listRuntimes)
	refreshModels := application.NewRefreshModelCatalog(
		listRuntimes, cliCatalog, snapshots, repository, func() time.Time { return time.Now().UTC() }, deps.Logger)
	catalogStatus := application.NewGetModelCatalogStatus(snapshots)
	logins := deps.CLILogins
	if logins == nil {
		logins = clilogin.NewRunner()
	}
	subscriptionSessions := application.NewSubscriptionSessions(cli.NewSubscriptionSessionAdapter(logins, map[models.AgentRuntime]string{
		models.RuntimeClaude: deps.ClaudeBin,
		models.RuntimeCodex:  deps.CodexBin,
	}))
	return &Module{
		GetAgentSettings:      getSettings,
		ListModels:            listModels,
		ListProfiles:          listProfiles,
		ListRuntimes:          listRuntimes,
		ResolveRuntime:        application.NewResolveRuntime(listRuntimes),
		UpdateAgentSettings:   update,
		PrepareLaunch:         application.NewPrepareLaunch(repository, pin),
		IsAgentChosen:         isAgentChosen,
		ChooseAgent:           chooseAgent,
		ModelCatalog:          snapshotCatalog,
		RefreshModelCatalog:   refreshModels,
		GetModelCatalogStatus: catalogStatus,
		runtimeCatalog:        cliCatalog,
		restoreRuntimes:       application.NewRestoreRuntimes(snapshots, cliCatalog),
		handlers: inbound.NewHandlers(getSettings, update, listModels, listProfiles, listRuntimes).
			WithNotifier(deps.Notifier).
			WithRuntimeRescan(application.NewRescanRuntimes(cliCatalog)).
			WithModelCatalog(catalogStatus, refreshModels).
			WithAgentPrompt(deps.Logger, isAgentChosen, chooseAgent).
			WithSubscriptionSessions(subscriptionSessions),
	}
}
