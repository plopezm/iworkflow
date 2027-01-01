package main

import (
	"context"
	"fmt"
	"time"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/irelay"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/symbols"
)

// nodeSymbolIndex answers the symbol route of the node from the project_tree symbol searcher. The node binary is where the
// two meet: the node package never imports a module, and the searcher answers the same way it does for a local root.
type nodeSymbolIndex struct {
	searcher *symbols.Searcher
}

var _ irelay.SymbolIndex = nodeSymbolIndex{}

// newNodeSymbolIndex builds the index the node serves its symbol route from. Each node keeps its own index under its data
// folder.
func newNodeSymbolIndex(dataDir string) nodeSymbolIndex {
	return nodeSymbolIndex{searcher: symbols.NewSearcher(symbols.Config{IndexDir: symbols.DefaultIndexDir(dataDir), IndexMaxAge: time.Minute})}
}

// Search returns the declarations under root whose names approximately match text, as the wire type.
func (n nodeSymbolIndex) Search(ctx context.Context, root string, text string, limit int) ([]relayproto.WorktreeSymbol, error) {
	query, err := models.NewSymbolQuery(text, limit)
	if err != nil {
		return nil, fmt.Errorf("build the symbol query: %w", err)
	}
	found, err := n.searcher.Search(ctx, root, query)
	if err != nil {
		return nil, fmt.Errorf("search the symbols of %s: %w", root, err)
	}
	out := make([]relayproto.WorktreeSymbol, 0, len(found))
	for _, symbol := range found {
		out = append(out, relayproto.WorktreeSymbol{
			Name: symbol.Name(),
			Kind: string(symbol.Kind()),
			Path: symbol.Path(),
			Line: symbol.Line(),
		})
	}
	return out, nil
}

var _ irelay.Navigator = nodeSymbolIndex{}

// Definitions returns the candidates of name in root, ranked for file, as the wire type. The searcher does the ranking, so the
// node answers what a local task answers.
func (n nodeSymbolIndex) Definitions(ctx context.Context, root string, name string, file string) (relayproto.WorktreeDefinitionsResult, error) {
	found, err := n.searcher.Definitions(ctx, root, name, file)
	if err != nil {
		return relayproto.WorktreeDefinitionsResult{}, fmt.Errorf("find the definitions of %s in %s: %w", name, root, err)
	}
	out := relayproto.WorktreeDefinitionsResult{Definitions: make([]relayproto.WorktreeDefinition, 0, len(found.Definitions)), Truncated: found.Truncated}
	for _, definition := range found.Definitions {
		symbol := definition.Symbol()
		out.Definitions = append(out.Definitions, relayproto.WorktreeDefinition{
			Name: symbol.Name(),
			Kind: string(symbol.Kind()),
			Path: symbol.Path(),
			Line: symbol.Line(),
			Rank: definition.Rank().Wire(),
		})
	}
	return out, nil
}

// Imports returns the files the import on line of file resolves to under root, as the wire type.
func (n nodeSymbolIndex) Imports(ctx context.Context, root string, file string, line int) (relayproto.WorktreeImportsResult, error) {
	found, err := n.searcher.Imports(ctx, root, file, line)
	if err != nil {
		return relayproto.WorktreeImportsResult{}, fmt.Errorf("resolve the import of %s:%d in %s: %w", file, line, root, err)
	}
	out := relayproto.WorktreeImportsResult{Targets: make([]relayproto.WorktreeLocation, 0, len(found.Targets)), Truncated: found.Truncated}
	for _, target := range found.Targets {
		out.Targets = append(out.Targets, relayproto.WorktreeLocation{Path: target.Path(), Line: target.Line()})
	}
	return out, nil
}
