// Package di is the composition root of the project_tree module: it builds the adapters, the use cases
// and the handlers, and exposes the routes and the dock tabs that the parent registers.
package di

import (
	"context"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/modules/project_tree/application"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
	"iworkflow/internal/modules/project_tree/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/contentsearch"
	"iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/fs"
	"iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/git"
	"iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/symbols"
	"iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/workspaceroot"
	"iworkflow/internal/modules/project_tree/presentation/state"
)

// Deps are the resources the module needs from the composition root. Both lookups are required.
type Deps struct {
	// Workspaces resolves workspace directories; the workspaces module provides it.
	Workspaces outbound.WorkspaceRootLookup
	// Tasks resolves task worktrees; the tasks module provides it.
	Tasks outbound.WorkspaceRootLookup
	// NodeDirectories lists the worktrees that live on an irelay node; the composition root binds it to the tasks module.
	// Optional: nil makes a node task's tree fail instead of being read from this PC.
	NodeDirectories outbound.RemoteDirectoryReaderPort
	// NodeWorktrees reads the files, changes and searches of the task worktrees that live on an irelay node. The composition
	// root binds it to the relay bridge. Optional: nil makes a node task fail instead of being read from this PC, and its
	// changes are refused either way.
	NodeWorktrees outbound.RemoteWorktreePort
	// Symbols configures the symbol index of the local workspaces: where its files are kept and its timings. The zero
	// value keeps the indexes in memory with the defaults.
	Symbols symbols.Config
}

// Module exposes the use cases of the project_tree module, its routes and its dock tabs.
type Module struct {
	ListDirectory *application.ListProjectDirectory
	ReadFile      *application.ReadProjectFile
	ReadImage     *application.ReadProjectImage
	WriteFile     *application.WriteProjectFile
	GitChanges    *application.ListProjectGitChanges
	FileBase      *application.ReadProjectFileBase
	StagePaths    *application.StageProjectPaths
	UnstagePaths  *application.UnstageProjectPaths
	DiscardPaths  *application.DiscardProjectPaths
	CommitChanges *application.CommitProjectChanges
	SearchFiles   *application.SearchProjectFiles
	SearchContent *application.SearchProjectContent
	SearchSymbols *application.SearchProjectSymbols
	// SearchEverywhere searches the file names and the content of one project root, for the search window of a task.
	SearchEverywhere *application.SearchEverywhere
	// FindDefinitions answers a go-to-definition, FindReferences the uses of a name and ResolveImport the files an import names.
	FindDefinitions *application.FindDefinitions
	FindReferences  *application.FindReferences
	ResolveImport   *application.ResolveImport

	symbolIndex *symbols.Searcher
	handlers    *inbound.Handlers
}

// NewModule wires the adapters into the use cases and the use cases into the handlers.
func NewModule(deps Deps) *Module {
	roots := workspaceroot.NewResolverAdapter(deps.Workspaces, deps.Tasks)
	reader := fs.NewDirectoryReader()
	files := fs.NewFileStore()
	status := git.NewStatusAdapter()
	search := git.NewFileSearchAdapter()
	index := symbols.NewSearcher(deps.Symbols)
	content := contentsearch.New()
	// A saved file refreshes the symbol index of its workspace; the index listens to the use case, never the other way round.
	writeFile := application.NewWriteProjectFile(roots, files, deps.NodeWorktrees)
	writeFile.SetChanges(index)
	module := &Module{
		symbolIndex:      index,
		ListDirectory:    application.NewListProjectDirectory(roots, reader, deps.NodeDirectories),
		ReadFile:         application.NewReadProjectFile(roots, files, deps.NodeWorktrees),
		ReadImage:        application.NewReadProjectImage(roots, files, deps.NodeWorktrees),
		WriteFile:        writeFile,
		GitChanges:       application.NewListProjectGitChanges(roots, status, deps.NodeWorktrees),
		FileBase:         application.NewReadProjectFileBase(roots, status, deps.NodeWorktrees),
		StagePaths:       application.NewStageProjectPaths(roots, status),
		UnstagePaths:     application.NewUnstageProjectPaths(roots, status),
		DiscardPaths:     application.NewDiscardProjectPaths(roots, status),
		CommitChanges:    application.NewCommitProjectChanges(roots, status),
		SearchFiles:      application.NewSearchProjectFiles(roots, search, deps.NodeWorktrees),
		SearchContent:    application.NewSearchProjectContent(roots, content, deps.NodeWorktrees),
		SearchSymbols:    application.NewSearchProjectSymbols(roots, index, deps.NodeWorktrees),
		SearchEverywhere: application.NewSearchEverywhere(roots, search, content, deps.NodeWorktrees, deps.NodeWorktrees),
		FindDefinitions:  application.NewFindDefinitions(roots, index, deps.NodeWorktrees),
		ResolveImport:    application.NewResolveImport(roots, index, deps.NodeWorktrees),
	}
	module.FindReferences = application.NewFindReferences(module.SearchContent)
	module.handlers = inbound.NewHandlers(inbound.UseCases{
		ListDirectory:   module.ListDirectory,
		ReadFile:        module.ReadFile,
		ReadImage:       module.ReadImage,
		WriteFile:       module.WriteFile,
		GitChanges:      module.GitChanges,
		FileBase:        module.FileBase,
		StagePaths:      module.StagePaths,
		UnstagePaths:    module.UnstagePaths,
		DiscardPaths:    module.DiscardPaths,
		CommitChanges:   module.CommitChanges,
		SearchFiles:     module.SearchFiles,
		SearchContent:   module.SearchContent,
		FindDefinitions: module.FindDefinitions,
		FindReferences:  module.FindReferences,
		ResolveImport:   module.ResolveImport,
	})
	return module
}

// Symbols is the symbol index of the module. The composition root signals its changes and releases or forgets it.
func (m *Module) Symbols() *symbols.Searcher { return m.symbolIndex }

// CloseSymbols stops the background work of the symbol index at shutdown.
func (m *Module) CloseSymbols() { m.symbolIndex.Close() }

// Routes mounts the fragment endpoints of the module. It satisfies web.Module.
func (m *Module) Routes(r chi.Router) {
	m.handlers.Routes(r)
}

// Tabs returns the dock routes of the module: the project root of a workspace and its files. The
// composition root adds them to the dock registry.
func (m *Module) Tabs() []dock.Route {
	return []dock.Route{m.handlers.TreeTab(), m.handlers.FileTab()}
}

// RoutedFiles returns the editor endpoints of a file under routes, for a screen that mounts them under its own routes (a
// related project of a task). The caller checks the scope of each request before it serves it.
func (m *Module) RoutedFiles(routes state.FileRoutes) inbound.RoutedFiles {
	return m.handlers.RoutedFiles(routes)
}

// RenderTree is the project root page for a wire scope. Other modules may embed it.
func (m *Module) RenderTree(ctx context.Context, scope string) templ.Component {
	return m.handlers.RenderTree(ctx, scope)
}

// RenderFile is the editor page of one file of a wire scope. Other modules may embed it.
func (m *Module) RenderFile(ctx context.Context, scope string, path string) templ.Component {
	return m.handlers.RenderFile(ctx, scope, path)
}

// RenderChanges is the changes panel of a scope, for the task views that embed it.
func (m *Module) RenderChanges(ctx context.Context, scope models.ProjectScope) templ.Component {
	return m.handlers.RenderChanges(ctx, scope)
}

// TreePanel is the tree without its page, for the task views that embed it.
func (m *Module) TreePanel(ctx context.Context, rawScope string) templ.Component {
	return m.handlers.TreePanel(ctx, rawScope)
}

// ChangesPanel is the changes panel of a wire scope, for the task views that embed it.
func (m *Module) ChangesPanel(ctx context.Context, rawScope string) templ.Component {
	return m.handlers.ChangesPanel(ctx, rawScope)
}
