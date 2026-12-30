// Package di is the composition root of the workspaces module: it builds the adapters, the use cases
// and the HTTP handlers, and exposes the routes and the dock tabs the parent registers.
package di

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/folderpicker"
	"iworkflow/internal/modules/workspaces/application"
	"iworkflow/internal/modules/workspaces/domain/models"
	"iworkflow/internal/modules/workspaces/domain/ports/outbound"
	"iworkflow/internal/modules/workspaces/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/workspaces/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/workspaces/infrastructure/adapters/outbound/fs"
	"iworkflow/internal/modules/workspaces/infrastructure/adapters/outbound/git"
	"iworkflow/internal/modules/workspaces/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/workspaces/presentation/components"
	"iworkflow/internal/modules/workspaces/presentation/pages"
	"iworkflow/internal/modules/workspaces/presentation/state"
)

// Deps are the resources the module needs from the composition root.
type Deps struct {
	DB *sql.DB
	// HomeDir is the folder the directory browser starts in, and the only folder it may create into.
	HomeDir string
	// Tasks deletes the tasks of a workspace; it is provided by the tasks module.
	Tasks outbound.WorkspaceTasks
	// AgentsFiles gives access to the stored AGENTS.md files; it is provided by the agents_files module.
	AgentsFiles outbound.AgentsFiles
	// AgentRuntimes lists the agents a workspace can take as its default; it is provided by the agent_settings module.
	AgentRuntimes outbound.AgentRuntimes
	// Memory reads what the memory provider remembers about the workspaces. Nil means no provider is wired,
	// and the rows show no memory chip.
	Memory outbound.MemorySummaryPort
	// Groups tells the group of each workspace, for the group chip and the group selector. Nil shows neither.
	Groups inbound.GroupDirectory
	// Logger is the project logger; a failed memory read is logged through it. Nil falls back to the default logger.
	Logger *slog.Logger
}

// Module exposes the use cases, the routes and the dock tabs of the workspaces module.
type Module struct {
	Register          *application.RegisterWorkspace
	List              *application.ListWorkspaces
	Get               *application.GetWorkspace
	Update            *application.UpdateWorkspace
	Delete            *application.DeleteWorkspace
	BrowseDirectories *application.BrowseDirectories
	CreateDirectory   *application.CreateDirectory
	ListAgentsFiles   *application.ListAgentsFileOptions
	// ListBranchChoices lists the branches of a repository for the base branch field.
	ListBranchChoices *application.ListBranchChoices
	// ListAgentRuntimes lists the agents a workspace can take as its default.
	ListAgentRuntimes *application.ListAgentRuntimes
	// ListWithMemory lists the workspaces with the memory summary of each row.
	ListWithMemory *application.ListWorkspacesWithMemory
	handlers       *inbound.Handlers
	// picker is the folder picker of the registration form, the shared one (see folderpicker).
	picker *folderpicker.Handler
}

// NewModule wires the adapters into the use cases and the use cases into the handlers.
func NewModule(deps Deps) *Module {
	repository := persistence.NewWorkspaceRepository(deps.DB)
	gitRepository := git.NewRepositoryAdapter()
	browser := fs.NewDirectoryBrowser(deps.HomeDir)
	clock := application.Clock(func() time.Time { return time.Now().UTC() })
	list := application.NewListWorkspaces(repository)
	module := &Module{
		Register:          application.NewRegisterWorkspace(repository, gitRepository, deps.AgentsFiles, deps.AgentRuntimes, clock, application.IDGenerator(models.NewWorkspaceID)),
		List:              list,
		ListWithMemory:    application.NewListWorkspacesWithMemory(list, deps.Memory, deps.Logger),
		Get:               application.NewGetWorkspace(repository),
		Update:            application.NewUpdateWorkspace(repository, gitRepository, deps.AgentsFiles, deps.AgentRuntimes, deps.Tasks),
		Delete:            application.NewDeleteWorkspace(repository, deps.Tasks),
		BrowseDirectories: application.NewBrowseDirectories(browser, deps.HomeDir),
		CreateDirectory:   application.NewCreateDirectory(browser),
		ListAgentsFiles:   application.NewListAgentsFileOptions(deps.AgentsFiles),
		ListBranchChoices: application.NewListBranchChoices(gitRepository),
		ListAgentRuntimes: application.NewListAgentRuntimes(deps.AgentRuntimes),
	}
	module.handlers = inbound.NewHandlers(inbound.UseCases{
		Register:          module.Register,
		List:              module.List,
		Get:               module.Get,
		Update:            module.Update,
		Delete:            module.Delete,
		ListAgentsFiles:   module.ListAgentsFiles,
		ListBranchChoices: module.ListBranchChoices,
		ListAgentRuntimes: module.ListAgentRuntimes,
		ListWithMemory:    module.ListWithMemory,
		Groups:            deps.Groups,
	})
	module.picker = folderpicker.New(components.FolderTarget, module.FolderBrowser())
	return module
}

// FolderBrowser lists and creates the folders of the server the way the registration picker does: the home folder
// is where browsing starts, and creation is confined to it. The composition root hands it to the other modules whose
// screens pick a folder, so they share one browser and its rules.
func (m *Module) FolderBrowser() folderpicker.Browser {
	return folderpicker.Browser{
		List: func(ctx context.Context, path string) (folderpicker.Listing, error) {
			listing, err := m.BrowseDirectories.Execute(ctx, path)
			if err != nil {
				return folderpicker.Listing{}, err //nolint:wrapcheck // The domain error text is user-visible and must stay identical.
			}
			view := dto.FromDirectoryListing(listing)
			entries := make([]folderpicker.Entry, 0, len(view.Entries))
			for _, entry := range view.Entries {
				entries = append(entries, folderpicker.Entry{Name: entry.Name, Path: entry.Path, IsGitRepo: entry.IsGitRepo})
			}
			return folderpicker.Listing{Path: view.Path, Parent: derefPath(view.Parent), Entries: entries}, nil
		},
		Create: func(ctx context.Context, parent string, name string) (string, error) {
			return m.CreateDirectory.Execute(ctx, parent, name) //nolint:wrapcheck // The domain error text is user-visible and must stay identical.
		},
		CheckCreate: func(parent string, name string) error {
			return m.CreateDirectory.Check(parent, name) //nolint:wrapcheck // The domain error text is user-visible and must stay identical.
		},
	}
}

// derefPath is the value of an optional path, empty when it is absent.
func derefPath(path *string) string {
	if path == nil {
		return ""
	}
	return *path
}

// Routes mounts the htmx endpoints of the module, the folder picker included.
func (m *Module) Routes(r chi.Router) {
	m.handlers.Mount(r)
	m.picker.Mount(r)
}

// Tabs returns the dock routes of the module: the workspaces list, the registration page and the edit page of one workspace.
// The parent registers them in the dock registry.
func (m *Module) Tabs() []dock.Route {
	return []dock.Route{
		{
			Name:    "workspaces",
			Pattern: state.ListPath,
			Icon:    "▤",
			Title: func(ctx context.Context, _ dock.Params) string {
				return pages.ListTitle(ctx)
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.ListTab(ctx, params)
			},
		},
		{
			Name:    "workspace_edit",
			Pattern: "/workspaces/{id}/edit",
			Icon:    "✎",
			Title: func(ctx context.Context, _ dock.Params) string {
				return pages.EditTitle(ctx)
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.EditTab(ctx, params)
			},
		},
		{
			Name:    "workspace_new",
			Pattern: state.NewPath,
			Icon:    "+",
			Title: func(ctx context.Context, _ dock.Params) string {
				return pages.NewTitle(ctx)
			},
			Render: func(ctx context.Context, params dock.Params) templ.Component {
				return m.handlers.NewTab(ctx, params)
			},
		},
	}
}
