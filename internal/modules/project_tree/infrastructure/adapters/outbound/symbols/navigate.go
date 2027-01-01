package symbols

import (
	"context"
	"fmt"
	"path/filepath"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// The code navigation of a local root: the candidates of a go-to-definition come from the symbol index, and the files an import
// names are resolved from the files git lists for the root. Neither indexes references; find-references is a content search.

var _ outbound.NavigationPort = (*Searcher)(nil)

// Definitions returns the declarations of root whose name is exactly name, ranked for a go-to-definition asked from file. The
// ranks are the same file, a file file imports, a file of the same language, and the rest. A file the index or the disk no
// longer holds ranks nothing as imported, and a name nothing declares is an empty result.
func (s *Searcher) Definitions(ctx context.Context, root string, name string, file string) (models.DefinitionResult, error) {
	if !filepath.IsAbs(root) {
		return models.DefinitionResult{}, treeerrors.InvalidPath(root) //nolint:wrapcheck // domain error, text shown to the user
	}
	if err := ctx.Err(); err != nil {
		return models.DefinitionResult{}, fmt.Errorf("definition lookup cancelled: %w", err)
	}
	declared, err := s.index.all(ctx, root)
	if err != nil {
		return models.DefinitionResult{}, err
	}
	imported, err := importedPaths(ctx, root, file)
	if err != nil {
		return models.DefinitionResult{}, err
	}
	var defs []models.Definition
	for _, symbol := range declared {
		if symbol.Name() != name {
			continue
		}
		definition, err := models.NewDefinition(symbol, models.RankDefinition(symbol, file, imported))
		if err != nil {
			continue
		}
		defs = append(defs, definition)
	}
	models.SortDefinitions(defs)
	truncated := len(defs) > models.MaxDefinitionResults
	defs = defs[:min(len(defs), models.MaxDefinitionResults)]
	return models.DefinitionResult{Definitions: defs, Truncated: truncated}, nil
}

// Imports returns the files the import statement that starts on line of file resolves to. The line is the line the statement
// starts on, as the index reads it. A statement that names nothing of the project resolves to no file, without an error.
func (s *Searcher) Imports(ctx context.Context, root string, file string, line int) (models.ImportResult, error) {
	if !filepath.IsAbs(root) {
		return models.ImportResult{}, treeerrors.InvalidPath(root) //nolint:wrapcheck // domain error, text shown to the user
	}
	if err := ctx.Err(); err != nil {
		return models.ImportResult{}, fmt.Errorf("import resolution cancelled: %w", err)
	}
	r, err := newResolver(ctx, root)
	if err != nil {
		return models.ImportResult{}, err
	}
	content, ok := readIndexable(root, r.realRoot, file)
	if !ok {
		return models.ImportResult{}, treeerrors.PathNotFound(file) //nolint:wrapcheck // domain error, text shown to the user
	}
	_, imports := extractFacts(file, content)
	var targets []string
	for _, imp := range imports {
		if imp.Line() == line {
			targets = append(targets, r.resolve(file, imp.Target())...)
		}
	}
	return importResultOf(targets), nil
}

// importedPaths is the set of project files the imports of file resolve to. It is empty for no file, and for a file that
// cannot be read.
func importedPaths(ctx context.Context, root string, file string) (map[string]bool, error) {
	imported := map[string]bool{}
	if file == "" {
		return imported, nil
	}
	r, err := newResolver(ctx, root)
	if err != nil {
		return nil, err
	}
	content, ok := readIndexable(root, r.realRoot, file)
	if !ok {
		return imported, nil
	}
	_, imports := extractFacts(file, content)
	for _, imp := range imports {
		for _, target := range r.resolve(file, imp.Target()) {
			imported[target] = true
		}
	}
	return imported, nil
}
