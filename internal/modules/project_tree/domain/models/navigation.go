package models

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
)

// Limits of code navigation, so one click cannot flood the editor.
const (
	// MaxDefinitionResults is the largest number of candidates a go-to-definition answers.
	MaxDefinitionResults int = MaxSymbolResults
	// MaxImportTargets is the largest number of files one import resolves to (a Go package can have many).
	MaxImportTargets int = 50
	// MaxReferenceResults is the largest number of references a find-references answers.
	MaxReferenceResults int = 200
)

// ErrInvalidNavigation is wrapped by the constructors of the navigation values when a field breaks their invariants.
var ErrInvalidNavigation = errors.New("invalid navigation result")

// DefinitionRank says how well a candidate of a go-to-definition fits the file it was asked from. Lower is better.
type DefinitionRank uint8

// The ranks of a candidate, best first.
const (
	RankSameFile DefinitionRank = iota + 1
	RankImported
	RankSameLanguage
	RankOther
)

// Wire returns the name of the rank in the protocol and the HTTP answers.
func (r DefinitionRank) Wire() string {
	switch r {
	case RankSameFile:
		return "same_file"
	case RankImported:
		return "imported"
	case RankSameLanguage:
		return "same_language"
	case RankOther:
		return "other"
	default:
		return ""
	}
}

// ParseDefinitionRank reads the wire name of a rank. It reports false for a name this module does not know.
func ParseDefinitionRank(wire string) (DefinitionRank, bool) {
	for _, rank := range []DefinitionRank{RankSameFile, RankImported, RankSameLanguage, RankOther} {
		if rank.Wire() == wire {
			return rank, true
		}
	}
	return 0, false
}

// NavigationName checks the name a go-to-definition or a find-references looks for: one non-blank word of at most
// MaxSymbolQueryLength characters, with no white space inside. It returns the trimmed name.
func NavigationName(text string) (string, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", treeerrors.InvalidRequest("el nombre está vacío") //nolint:wrapcheck // domain error, text shown to the user
	}
	if utf8.RuneCountInString(trimmed) > MaxSymbolQueryLength {
		return "", treeerrors.InvalidRequest("el nombre es demasiado largo") //nolint:wrapcheck // domain error, text shown to the user
	}
	if strings.ContainsFunc(trimmed, unicode.IsSpace) {
		return "", treeerrors.InvalidRequest("el nombre debe ser una sola palabra") //nolint:wrapcheck // domain error, text shown to the user
	}
	return trimmed, nil
}

// Definition is a declaration that a go-to-definition answers, with the rank it got. Build it with NewDefinition.
type Definition struct {
	symbol Symbol
	rank   DefinitionRank
}

// NewDefinition pairs a symbol with its rank, which must be one of the known ranks.
func NewDefinition(symbol Symbol, rank DefinitionRank) (Definition, error) {
	if rank.Wire() == "" {
		return Definition{}, fmt.Errorf("%w: unknown rank %d", ErrInvalidNavigation, rank)
	}
	return Definition{symbol: symbol, rank: rank}, nil
}

// Symbol is the declaration.
func (d Definition) Symbol() Symbol { return d.symbol }

// Rank is how well the declaration fits the file the definition was asked from.
func (d Definition) Rank() DefinitionRank { return d.rank }

// DefinitionResult holds the candidates of a go-to-definition, best first. Truncated is set when candidates beyond
// MaxDefinitionResults were dropped.
type DefinitionResult struct {
	Definitions []Definition
	Truncated   bool
}

// Location is a file of the project and a 1-based line of it. Path is `/`-separated and relative to the project root.
// Build it with NewLocation.
type Location struct {
	path string
	line int
}

// NewLocation validates the fields: path is a plain relative file path that is not empty and line is at least 1.
func NewLocation(path string, line int) (Location, error) {
	if path == "" || ValidateRelative(path) != nil {
		return Location{}, fmt.Errorf("%w: path %q is not a relative file path", ErrInvalidNavigation, path)
	}
	if line < 1 {
		return Location{}, fmt.Errorf("%w: line %d is below 1", ErrInvalidNavigation, line)
	}
	return Location{path: path, line: line}, nil
}

// Path is the file, relative to the project root, with `/` separators.
func (l Location) Path() string { return l.path }

// Line is the 1-based line of the location.
func (l Location) Line() int { return l.line }

// ImportResult holds the files an import resolves to. An import of an external dependency resolves to none. Truncated is
// set when files beyond MaxImportTargets were dropped.
type ImportResult struct {
	Targets   []Location
	Truncated bool
}

// Reference is one use of a name: its location, its 1-based column and the text of its line. Build it with NewReference.
type Reference struct {
	location Location
	column   int
	length   int
	snippet  string
}

// NewReference validates the location and the column, which is 1-based, and keeps the length and the snippet.
func NewReference(location Location, column int, length int, snippet string) (Reference, error) {
	if column < 1 {
		return Reference{}, fmt.Errorf("%w: column %d is below 1", ErrInvalidNavigation, column)
	}
	if length < 0 {
		return Reference{}, fmt.Errorf("%w: length %d is negative", ErrInvalidNavigation, length)
	}
	return Reference{location: location, column: column, length: length, snippet: snippet}, nil
}

// Location is the file and line of the reference.
func (r Reference) Location() Location { return r.location }

// Column is the 1-based column of the reference.
func (r Reference) Column() int { return r.column }

// Length is the length of the reference, in characters.
func (r Reference) Length() int { return r.length }

// Snippet is the text of the line of the reference.
func (r Reference) Snippet() string { return r.snippet }

// ReferenceResult holds the references of a name. Truncated is set when references beyond the limit were dropped, or
// when the content search itself dropped files.
type ReferenceResult struct {
	References []Reference
	Truncated  bool
}

// FlattenReferences turns the matches of a whole-word content search into references, in the order of the search, and
// keeps at most limit of them. truncated tells whether the search already dropped files; it is carried into the result
// (pure).
func FlattenReferences(files []ContentFile, truncated bool, limit int) ReferenceResult {
	result := ReferenceResult{Truncated: truncated}
	for _, file := range files {
		if file.Total > len(file.Matches) {
			result.Truncated = true
		}
		for _, match := range file.Matches {
			if len(result.References) >= limit {
				result.Truncated = true
				return result
			}
			location, err := NewLocation(file.Path, match.Line)
			if err != nil {
				continue
			}
			reference, err := NewReference(location, match.Col, match.Len, match.Snippet)
			if err != nil {
				continue
			}
			result.References = append(result.References, reference)
		}
	}
	return result
}

// languageByExtension groups the extensions that one language's declarations and imports share. A templ file is Go.
var languageByExtension = map[string]string{
	".go":    "go",
	".templ": "go",
	".js":    "javascript",
	".jsx":   "javascript",
	".mjs":   "javascript",
	".cjs":   "javascript",
	".ts":    "javascript",
	".tsx":   "javascript",
	".mts":   "javascript",
	".cts":   "javascript",
	".rs":    "rust",
	".py":    "python",
	".pyi":   "python",
	".java":  "java",
	".dart":  "dart",
}

// LanguageOf names the language of a file by its extension, or returns "" for a file of no known language (pure).
func LanguageOf(relative string) string {
	return languageByExtension[strings.ToLower(filepath.Ext(relative))]
}

// RankDefinition ranks a declaration for a go-to-definition asked from the file from: the same file first, then a file the
// asking file imports, then a file of the same language, then the rest. imported holds the paths the asking file imports
// (pure).
func RankDefinition(symbol Symbol, from string, imported map[string]bool) DefinitionRank {
	switch {
	case from != "" && symbol.Path() == from:
		return RankSameFile
	case imported[symbol.Path()]:
		return RankImported
	case from != "" && LanguageOf(from) != "" && LanguageOf(symbol.Path()) == LanguageOf(from):
		return RankSameLanguage
	default:
		return RankOther
	}
}

// SortDefinitions orders the candidates best first: by rank, then by path, then by line (in place, pure).
func SortDefinitions(defs []Definition) {
	slices.SortStableFunc(defs, func(a Definition, b Definition) int {
		if a.rank != b.rank {
			return int(a.rank) - int(b.rank)
		}
		if c := strings.Compare(a.symbol.Path(), b.symbol.Path()); c != 0 {
			return c
		}
		return a.symbol.Line() - b.symbol.Line()
	})
}
