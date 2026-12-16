// Package di is the composition root of the summaries module. It builds the file store, the PDF renderer, the use
// cases and the handlers from the ports the composition root binds: the module imports no other feature.
package di

import (
	"context"
	"database/sql"
	"fmt"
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
	// Replies gives the messages the agent of a task wrote; the key points are read from them when a task finishes.
	Replies outbound.ReplySource
	// DB holds the key points of the tasks and the switch of the summary block, both saved in the database.
	DB *sql.DB
	// Dir is the folder the summaries are saved in (the data folder, under summaries/).
	Dir string
	// Now is the clock that sets the default range of the screen; nil means time.Now.
	Now func() time.Time
}

// Module exposes the dock tab, the fragment routes, the instruction of the prompts and the shutdown of the background
// generation.
type Module struct {
	jobs        *application.SummaryJobs
	capture     *application.CaptureKeyPoints
	instruction *application.GetPromptInstruction
	handlers    *inbound.Handlers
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
	keyPoints := persistence.NewKeyPointRepository(deps.DB)
	settings := persistence.NewSettingRepository(deps.DB)
	generate := application.NewGenerateSummary(deps.Tasks, deps.Links, settings, store, keyPoints)
	jobs := application.NewSummaryJobs(generate)
	capture := application.NewCaptureKeyPoints(deps.Tasks, deps.Replies, settings, keyPoints, now)
	handlers := inbound.NewHandlers(inbound.Deps{
		Candidates: application.NewListCandidates(deps.Tasks),
		Jobs:       jobs,
		List:       application.NewListSummaries(store),
		Read:       application.NewReadSummary(store),
		PDF:        application.NewConvertToPDF(store, renderer),
		GetSetting: application.NewGetCaptureSetting(settings),
		SetSetting: application.NewSetCaptureSetting(settings),
		Notes:      application.NewGetTaskNotes(deps.Tasks, keyPoints),
		Now:        now,
	})
	return &Module{
		jobs:        jobs,
		capture:     capture,
		instruction: application.NewGetPromptInstruction(settings),
		handlers:    handlers,
	}
}

// CaptureKeyPoints saves the key points of a finished task, read from the messages of its agent. It runs no agent,
// but it reads the messages from the database, so the caller runs it in the background.
func (m *Module) CaptureKeyPoints(ctx context.Context, taskID string) error {
	if err := m.capture.Execute(ctx, taskID); err != nil {
		return fmt.Errorf("capture the key points: %w", err)
	}
	return nil
}

// PromptInstruction is the text appended to the prompts the user sends to a task agent while the summary block switch
// is on, and "" otherwise.
func (m *Module) PromptInstruction(ctx context.Context) string {
	return m.instruction.Execute(ctx)
}

// Routes mounts the fragment and file routes. It implements web.Module.
func (m *Module) Routes(r chi.Router) {
	m.handlers.Mount(r)
}

// Tabs returns the dock routes of the summaries screen and of the notes of a task. A notes tab is opened from a row
// of the preview and titled with the task title.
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
		{
			Pattern: state.NotesPattern,
			Icon:    "≡",
			Title:   func(ctx context.Context, _ dock.Params) string { return pages.NotesTitle(ctx) },
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.NotesPane(ctx, params["id"])
			},
		},
	}
}

// Shutdown cancels the running generation and waits for it to end.
func (m *Module) Shutdown() {
	m.jobs.Shutdown()
}
