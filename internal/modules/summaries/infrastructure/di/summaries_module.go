// Package di is the composition root of the summaries module. It builds the file store, the PDF renderer, the use
// cases and the handlers from the ports the composition root binds: the module imports no other feature.
package di

import (
	"context"
	"database/sql"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/summaries/application"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/outbound/files"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/outbound/pdf"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/summaries/presentation/pages"
	"iworkflow/internal/modules/summaries/presentation/state"
)

// Deps are the ports and settings the module is built from. The composition root supplies every port.
type Deps struct {
	// Tasks lists the tasks.
	Tasks outbound.TaskSource
	// Links finds the Jira issue or the merge request of a task.
	Links outbound.LinkResolver
	// Replies gives the messages the agent of a task wrote; the agent that describes the task reads them.
	Replies outbound.ReplySource
	// DB holds the switch that makes the summaries use an agent.
	DB *sql.DB
	// AgentCatalog lists the agents and models the user can pick for the summaries.
	AgentCatalog outbound.AgentCatalog
	// Agent runs the agent that writes the request and the solution of each task.
	Agent outbound.AgentRunner
	// Dir is the folder the summaries are saved in (the data folder, under summaries/).
	Dir string
	// Now is the clock that sets the default range of the screen; nil means time.Now.
	Now func() time.Time
}

// Module exposes the dock tab, the fragment routes and the shutdown of the background generation.
type Module struct {
	jobs     *application.SummaryJobs
	handlers *inbound.Handlers
}

var _ web.Module = (*Module)(nil)

// NewModule builds the store, the renderer, the use cases and the handlers.
func NewModule(deps Deps) *Module {
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	store := files.NewFileStore(deps.Dir)
	renderer := pdf.NewRenderer()
	settings := persistence.NewSettingRepository(deps.DB)
	generate := application.NewGenerateSummary(deps.Tasks, deps.Links, settings, deps.Replies, deps.Agent, store)
	jobs := application.NewSummaryJobs(generate)
	handlers := inbound.NewHandlers(inbound.Deps{
		Candidates: application.NewListCandidates(deps.Tasks),
		Jobs:       jobs,
		List:       application.NewListSummaries(store),
		Read:       application.NewReadSummary(store),
		Delete:     application.NewDeleteSummary(store),
		PDF:        application.NewConvertToPDF(store, renderer),
		GetSetting: application.NewGetAgentSetting(settings),
		SetSetting: application.NewSetAgentSetting(settings),
		GetAgent:   application.NewGetAgentChoice(settings, deps.AgentCatalog),
		SetAgent:   application.NewSetAgentChoice(settings, deps.AgentCatalog),
		Now:        now,
	})
	return &Module{jobs: jobs, handlers: handlers}
}

// Routes mounts the fragment and file routes. It implements web.Module.
func (m *Module) Routes(r chi.Router) {
	m.handlers.Mount(r)
}

// Tabs returns the dock route of the summaries screen.
func (m *Module) Tabs() []dock.Route {
	return []dock.Route{
		{
			Name:    "summaries",
			Pattern: state.PagePath,
			Icon:    "≡",
			Title:   func(ctx context.Context, _ dock.Params) string { return pages.Title(ctx) },
			Render: func(ctx context.Context, _ dock.Params) templ.Component {
				return m.handlers.Tab(ctx)
			},
		},
	}
}

// Shutdown cancels the running generation and waits for it to end.
func (m *Module) Shutdown() {
	m.jobs.Shutdown()
}
