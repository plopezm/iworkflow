package di

import (
	"context"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// ModuleOption configures the optional parts of the bots module. Without options the module offers web_fetch with no
// exception (every local and private destination is blocked) and no web_search. Pass a nil option to skip it.
type ModuleOption func(*moduleSettings)

// moduleSettings holds what the options set.
type moduleSettings struct {
	search          tools.SearchConfig
	fetchExceptions outbound.FetchExceptions
	claude          api.ClaudeCodeConfig
}

// WithSearch selects the web search provider and its credentials. The zero config keeps web_search off. Nothing is read
// from the environment here; the composition root that needs a source reads it and passes this value.
func WithSearch(cfg tools.SearchConfig) ModuleOption {
	return func(s *moduleSettings) { s.search = cfg }
}

// WithClaudeCode sets how the claude CLI is found and run for claude-code providers: the binary (default `claude` on the
// PATH), the timeout, the concurrency and the output cap. Nothing is read from the environment here.
func WithClaudeCode(cfg api.ClaudeCodeConfig) ModuleOption {
	return func(s *moduleSettings) { s.claude = cfg }
}

// WithFetchExceptions sets the source of the per-bot exceptions for web_fetch. A nil source grants none.
func WithFetchExceptions(exceptions outbound.FetchExceptions) ModuleOption {
	return func(s *moduleSettings) { s.fetchExceptions = exceptions }
}

// emptyFetchExceptions is the default source: no bot has an exception, so every local and private destination stays
// blocked. A later screen stores the exceptions and replaces it.
type emptyFetchExceptions struct{}

// AllowedFor returns no exception.
func (emptyFetchExceptions) AllowedFor(_ context.Context, _ string) []outbound.FetchException {
	return nil
}

// newModuleSettings applies the options over the defaults.
func newModuleSettings(opts []ModuleOption) moduleSettings {
	settings := moduleSettings{fetchExceptions: emptyFetchExceptions{}}
	for _, opt := range opts {
		if opt != nil {
			opt(&settings)
		}
	}
	return settings
}
