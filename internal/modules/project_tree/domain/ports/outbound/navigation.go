package outbound

import (
	"context"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// NavigationPort answers the code navigation of one local project root. The root must be an absolute project root: every
// path it returns is relative to it and confined to it.
type NavigationPort interface {
	// Definitions returns the declarations whose name is exactly name, ranked for a go-to-definition asked from file. file may
	// be empty, and then no declaration ranks as the same file or as imported. No declaration of the name is an empty result.
	Definitions(ctx context.Context, root string, name string, file string) (models.DefinitionResult, error)
	// Imports returns the files the import statement that starts on line of file resolves to. An import of an external
	// dependency, or one that names nothing in the project, resolves to no file without an error.
	Imports(ctx context.Context, root string, file string, line int) (models.ImportResult, error)
}
