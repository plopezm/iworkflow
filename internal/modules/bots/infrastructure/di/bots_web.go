package di

import (
	"fmt"
	"net/netip"
	"path/filepath"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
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
	workspaces      outbound.WorkspaceCatalog
	tasks           outbound.BotTasks
	registry        outbound.WorkspaceRegistry
	appAddrs        []netip.AddrPort
	managedSearch   bool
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

// newLocalSearch supervises the managed instance. A fixed search provider (WithSearch) leaves it nothing to do.
func newLocalSearch(settings moduleSettings, dataDir string, bots outbound.BotRepository, saved outbound.WebSettingsStore) *application.LocalSearch {
	deps := application.LocalSearchDeps{Bots: bots, Settings: saved, Clock: systemClock{}}
	if settings.managedSearch && settings.search.Provider == "" {
		deps.Engine = searxng.New(filepath.Join(dataDir, searchFolder))
	}
	return application.NewLocalSearch(deps)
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
