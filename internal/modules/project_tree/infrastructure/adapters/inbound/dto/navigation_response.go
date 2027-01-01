package dto

import (
	"iworkflow/internal/modules/project_tree/domain/models"
)

// The JSON answers of the code navigation endpoints. Lists are never null, so a client reads an empty answer without a check.

// DefinitionsJSON is the answer of a go-to-definition: the candidates of the name, best first.
type DefinitionsJSON struct {
	Name      string           `json:"name"`
	Results   []DefinitionJSON `json:"results"`
	Truncated bool             `json:"truncated"`
}

// DefinitionJSON is one candidate: the declaration, its path relative to the project, its 1-based line and its rank for the
// asking file (same_file, imported, same_language or other).
type DefinitionJSON struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Path string `json:"path"`
	Line int    `json:"line"`
	Rank string `json:"rank"`
}

// ReferencesJSON is the answer of a find-references: the uses of the name.
type ReferencesJSON struct {
	Name      string          `json:"name"`
	Results   []ReferenceJSON `json:"results"`
	Truncated bool            `json:"truncated"`
}

// ReferenceJSON is one use: its path, 1-based line and column, its length in characters and the text of its line.
type ReferenceJSON struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Length  int    `json:"length"`
	Snippet string `json:"snippet"`
}

// ImportsJSON is the answer of an import resolution: the files the import on the line names.
type ImportsJSON struct {
	File      string         `json:"file"`
	Line      int            `json:"line"`
	Results   []LocationJSON `json:"results"`
	Truncated bool           `json:"truncated"`
}

// LocationJSON is a file and a 1-based line of it.
type LocationJSON struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

// ErrorJSON is the body of a failed navigation request: a code the client branches on, and the message to show.
type ErrorJSON struct {
	Error ErrorBodyJSON `json:"error"`
}

// ErrorBodyJSON holds the code and the message of a failure.
type ErrorBodyJSON struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// DefinitionsFrom builds the answer of a go-to-definition of name.
func DefinitionsFrom(name string, found models.DefinitionResult) DefinitionsJSON {
	out := DefinitionsJSON{Name: name, Results: make([]DefinitionJSON, 0, len(found.Definitions)), Truncated: found.Truncated}
	for _, definition := range found.Definitions {
		symbol := definition.Symbol()
		out.Results = append(out.Results, DefinitionJSON{
			Name: symbol.Name(),
			Kind: string(symbol.Kind()),
			Path: symbol.Path(),
			Line: symbol.Line(),
			Rank: definition.Rank().Wire(),
		})
	}
	return out
}

// ReferencesFrom builds the answer of a find-references of name.
func ReferencesFrom(name string, found models.ReferenceResult) ReferencesJSON {
	out := ReferencesJSON{Name: name, Results: make([]ReferenceJSON, 0, len(found.References)), Truncated: found.Truncated}
	for _, reference := range found.References {
		out.Results = append(out.Results, ReferenceJSON{
			Path:    reference.Location().Path(),
			Line:    reference.Location().Line(),
			Column:  reference.Column(),
			Length:  reference.Length(),
			Snippet: reference.Snippet(),
		})
	}
	return out
}

// ImportsFrom builds the answer of an import resolution of file at line.
func ImportsFrom(file string, line int, found models.ImportResult) ImportsJSON {
	out := ImportsJSON{File: file, Line: line, Results: make([]LocationJSON, 0, len(found.Targets)), Truncated: found.Truncated}
	for _, target := range found.Targets {
		out.Results = append(out.Results, LocationJSON{Path: target.Path(), Line: target.Line()})
	}
	return out
}
