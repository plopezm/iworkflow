package di

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"path/filepath"

	"iworkflow/internal/core/clilogin"
	"iworkflow/internal/core/folderpicker"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/searxng"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// ModuleOption configures the optional parts of the bots module. Without options the web settings are read from the
// database on every call: the saved search provider (none saved: web_search fails with no configuration) and the saved
// per-bot exceptions (none saved: every local and private destination stays blocked). Pass a nil option to skip it.
type ModuleOption func(*moduleSettings)

// moduleSettings holds what the options set.
type moduleSettings struct {
	search          tools.SearchConfig
	fetchExceptions outbound.FetchExceptions
	claude          api.ClaudeCodeConfig
	integrations    []outbound.Integration
	sources         []outbound.BotIntegrations
	workspaces      outbound.WorkspaceCatalog
	tasks           outbound.BotTasks
	registry        outbound.WorkspaceRegistry
	appAddrs        []netip.AddrPort
	logins          *clilogin.Runner
	managedSearch   bool
	logger          *slog.Logger
	firstRunGate    inbound.FirstRunGate
	folderBrowser   folderpicker.Browser
	// lifetime is the context the background ingests run on; the app gives its own, and Module.CloseKnowledge waits for them.
	lifetime context.Context
}

// WithSearch fixes the web search provider and its credentials instead of the saved ones. The zero config keeps the saved
// settings. Nothing is read from the environment here; the composition root that needs a source reads it and passes this value.
func WithSearch(cfg tools.SearchConfig) ModuleOption {
	return func(s *moduleSettings) { s.search = cfg }
}

// WithManagedSearch installs and runs a local SearXNG while a bot needs web search and no provider is saved. Without it
// nothing is downloaded or launched.
func WithManagedSearch() ModuleOption {
	return func(s *moduleSettings) { s.managedSearch = true }
}

// WithLogger sends the failures of the managed search instance and the reads of its first-run dialog that fail to the app log.
// Without it they are not logged.
func WithLogger(logger *slog.Logger) ModuleOption {
	return func(s *moduleSettings) { s.logger = logger }
}

// WithFirstRunGate answers whether the first-run questions asked before the managed search dialog are settled (the mode and
// the agent). Without it the dialog does not wait for them.
func WithFirstRunGate(gate inbound.FirstRunGate) ModuleOption {
	return func(s *moduleSettings) { s.firstRunGate = gate }
}

// WithClaudeCode sets how the claude CLI is found and run for claude-code providers: the binary (default `claude` on the
// PATH), the timeout, the concurrency and the output cap. Nothing is read from the environment here.
func WithClaudeCode(cfg api.ClaudeCodeConfig) ModuleOption {
	return func(s *moduleSettings) { s.claude = cfg }
}

// WithFetchExceptions sets the source of the per-bot exceptions for web_fetch and http_request. A nil source keeps the saved list.
func WithFetchExceptions(exceptions outbound.FetchExceptions) ModuleOption {
	return func(s *moduleSettings) { s.fetchExceptions = exceptions }
}

// newWebSources returns what the web tools read: the search provider and the fetch exceptions. A static search option
// replaces the saved search settings; a nil exceptions source keeps the saved per-bot exceptions. The saved reads happen
// on every call, so a change made in the screens applies without a restart.
func newWebSources(settings moduleSettings, saved *persistence.WebSettings, local outbound.LocalSearchState) (outbound.SearchProvider, outbound.FetchExceptions, error) {
	var search outbound.SearchProvider = tools.NewStoredSearch(saved).WithLocal(local)
	if settings.search.Provider != "" {
		static, err := tools.NewSearchProvider(settings.search)
		if err != nil {
			return nil, nil, fmt.Errorf("bot web search: %w", err)
		}
		search = static
	}
	exceptions := settings.fetchExceptions
	if exceptions == nil {
		exceptions = saved
	}
	return search, exceptions, nil
}

// newLocalSearch supervises the managed instance. A fixed search provider (WithSearch) leaves it nothing to do. Nothing is
// installed or started until the user has said yes: the consent store holds that answer.
func newLocalSearch(settings moduleSettings, dataDir string, bots outbound.BotRepository, saved outbound.WebSettingsStore, consent outbound.SearchConsentStore) *application.LocalSearch {
	folder := filepath.Join(dataDir, searchFolder)
	deps := application.LocalSearchDeps{Bots: bots, Settings: saved, Consent: consent, Clock: systemClock{}}
	if settings.logger != nil {
		deps.Log = searchLog{logger: settings.logger, folder: folder}
	}
	if settings.managedSearch && settings.search.Provider == "" {
		deps.Engine = searxng.New(folder)
	}
	return application.NewLocalSearch(deps)
}

// searchLog writes the failures and the unexpected exits of the managed instance to the app log, once per occurrence. The
// server log of a start failure is in the error; an exit has none, so the folder of the instance is named instead.
type searchLog struct {
	logger *slog.Logger
	folder string
}

var _ outbound.LocalSearchLog = searchLog{}

func (l searchLog) Failed(err error) {
	l.logger.Warn("the managed SearXNG failed; it is tried again later", "error", err)
}

func (l searchLog) Exited(err error) {
	l.logger.Warn("the managed SearXNG exited unexpectedly; its server.log is in its folder", "error", err, "folder", l.folder)
}

// newModuleSettings applies the options over the defaults.
func newModuleSettings(opts []ModuleOption) moduleSettings {
	settings := moduleSettings{}
	for _, opt := range opts {
		if opt != nil {
			opt(&settings)
		}
	}
	return settings
}
