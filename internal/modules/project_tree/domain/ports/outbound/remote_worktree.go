package outbound

import (
	"context"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// The ports below read a task worktree that lives on an irelay node. The scope names the task; the composition root
// binds them to the tasks module, which knows the node, so this module never imports the tasks or relay modules. A
// use case calls them only for a root that names a node (WorkspaceRoot.NodeID); a local root never reaches them.
//
// Each port is small and names one operation the viewer uses. The relative paths are workspace-relative and
// `/`-separated, and the node confines every one of them to the task worktree.

// RemoteFilePort reads the text of a file of a node worktree, and its committed version for the editor change bars.
type RemoteFilePort interface {
	// ReadFile returns the UTF-8 text file at relative, refused above the editable size or when it is not text.
	ReadFile(ctx context.Context, scope models.ProjectScope, relative string) (models.ProjectFile, error)
	// BaseContent returns the HEAD content of relative, or nil when git does not know the file.
	BaseContent(ctx context.Context, scope models.ProjectScope, relative string) (*string, error)
}

// RemoteImagePort checks and reads the images of a node worktree.
type RemoteImagePort interface {
	// CheckImage reports why the image at relative cannot be shown, without reading its bytes.
	CheckImage(ctx context.Context, scope models.ProjectScope, relative string) error
	// ReadImage returns the bytes of the image at relative; the caller sets its content type.
	ReadImage(ctx context.Context, scope models.ProjectScope, relative string) (models.ProjectImage, error)
}

// RemoteGitPort lists the changes of a node worktree, as the git panel shows them.
type RemoteGitPort interface {
	// Changes returns the paths of the worktree that differ from HEAD.
	Changes(ctx context.Context, scope models.ProjectScope) ([]models.GitChange, error)
}

// RemoteFileSearchPort lists the files of a node worktree that the `@` suggestions can offer.
type RemoteFileSearchPort interface {
	// Files returns every file of the worktree that git does not ignore, as `/`-separated relative paths.
	Files(ctx context.Context, scope models.ProjectScope) ([]string, error)
}

// RemoteContentSearchPort searches the text of a node worktree under the same limits as a local search.
type RemoteContentSearchPort interface {
	Search(ctx context.Context, scope models.ProjectScope, query models.ContentQuery) (models.ContentResult, error)
}

// RemoteFileWritePort saves a text file of a node worktree. The node checks the version the editor loaded, as a local save
// does, and writes only when the file is still that version or the one the user chose to overwrite.
type RemoteFileWritePort interface {
	// WriteFile overwrites the existing text file at relative with content. A file that changed on the node since the editor
	// loaded it is refused with the file conflict of the module, carrying the version on the node, and nothing is written.
	WriteFile(ctx context.Context, scope models.ProjectScope, relative string, content string, version string, overwrite string) error
}

// RemoteSymbolSearchPort finds the declarations of a node worktree by approximate name, under the same limits as a local
// search. The node answers from its own symbol index.
type RemoteSymbolSearchPort interface {
	SearchSymbols(ctx context.Context, scope models.ProjectScope, query models.SymbolQuery) ([]models.Symbol, error)
}

// RemoteNavigationPort answers the code navigation of a node worktree: the candidates of a go-to-definition and the files of an
// import. The node resolves both from its own files, under the same limits as a local navigation; references are read through
// RemoteContentSearchPort.
type RemoteNavigationPort interface {
	Definitions(ctx context.Context, scope models.ProjectScope, name string, file string) (models.DefinitionResult, error)
	Imports(ctx context.Context, scope models.ProjectScope, file string, line int) (models.ImportResult, error)
}

// RemoteWorktreePort is every read and write the viewer makes of a node worktree. The composition root binds one value to
// it, and each use case takes only the narrow port it needs.
type RemoteWorktreePort interface {
	RemoteFilePort
	RemoteImagePort
	RemoteGitPort
	RemoteFileSearchPort
	RemoteContentSearchPort
	RemoteFileWritePort
	RemoteSymbolSearchPort
	RemoteNavigationPort
}
