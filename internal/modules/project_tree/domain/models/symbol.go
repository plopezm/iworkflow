package models

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
)

// ErrInvalidSymbol is wrapped by NewSymbol when a field breaks the symbol invariants.
var ErrInvalidSymbol = errors.New("invalid symbol")

// SymbolKind is what a symbol is. Adapters may report kinds beyond the constants below.
type SymbolKind string

// Kinds the built-in index extracts.
const (
	KindFunction    SymbolKind = "function"
	KindMethod      SymbolKind = "method"
	KindClass       SymbolKind = "class"
	KindStruct      SymbolKind = "struct"
	KindInterface   SymbolKind = "interface"
	KindType        SymbolKind = "type"
	KindEnum        SymbolKind = "enum"
	KindTrait       SymbolKind = "trait"
	KindModule      SymbolKind = "module"
	KindTemplate    SymbolKind = "template"
	KindRecord      SymbolKind = "record"
	KindMixin       SymbolKind = "mixin"
	KindExtension   SymbolKind = "extension"
	KindConstructor SymbolKind = "constructor"
)

// Limits of a symbol search, so a broad query cannot flood the page.
const (
	// MaxSymbolQueryLength is the longest query text, in characters.
	MaxSymbolQueryLength int = 200
	// MaxSymbolResults is the largest number of symbols a search returns.
	MaxSymbolResults int = 100
)

// Symbol is a named declaration in a project file. Line is 1-based. Path is a `/`-separated path
// relative to the project root. Build it with NewSymbol.
type Symbol struct {
	name string
	kind SymbolKind
	path string
	line int
}

// NewSymbol validates the fields: name and kind are not blank, path is a plain relative file path and
// line is at least 1.
func NewSymbol(name string, kind SymbolKind, path string, line int) (Symbol, error) {
	if strings.TrimSpace(name) == "" {
		return Symbol{}, fmt.Errorf("%w: empty name", ErrInvalidSymbol)
	}
	if strings.TrimSpace(string(kind)) == "" {
		return Symbol{}, fmt.Errorf("%w: empty kind for %q", ErrInvalidSymbol, name)
	}
	if path == "" || ValidateRelative(path) != nil {
		return Symbol{}, fmt.Errorf("%w: path %q is not a relative file path", ErrInvalidSymbol, path)
	}
	if line < 1 {
		return Symbol{}, fmt.Errorf("%w: line %d is below 1", ErrInvalidSymbol, line)
	}
	return Symbol{name: name, kind: kind, path: path, line: line}, nil
}

// Name is the declared name.
func (s Symbol) Name() string { return s.name }

// Kind is what the declaration is.
func (s Symbol) Kind() SymbolKind { return s.kind }

// Path is the file, relative to the project root, with `/` separators.
func (s Symbol) Path() string { return s.path }

// Line is the 1-based line of the declaration.
func (s Symbol) Line() int { return s.line }

// SymbolQuery is the approximate name to look for, with the number of results wanted. Build it with
// NewSymbolQuery.
type SymbolQuery struct {
	text  string
	limit int
}

// NewSymbolQuery trims the text, which must then be non-empty and at most MaxSymbolQueryLength
// characters, and limit must be between 1 and MaxSymbolResults.
func NewSymbolQuery(text string, limit int) (SymbolQuery, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return SymbolQuery{}, treeerrors.InvalidSearch("el texto está vacío") //nolint:wrapcheck // domain error, text shown to the user
	}
	if utf8.RuneCountInString(trimmed) > MaxSymbolQueryLength {
		return SymbolQuery{}, treeerrors.InvalidSearch("el texto es demasiado largo") //nolint:wrapcheck // domain error, text shown to the user
	}
	if limit < 1 || limit > MaxSymbolResults {
		return SymbolQuery{}, treeerrors.InvalidSearch(fmt.Sprintf("el límite debe estar entre 1 y %d", MaxSymbolResults)) //nolint:wrapcheck // domain error, text shown to the user
	}
	return SymbolQuery{text: trimmed, limit: limit}, nil
}

// Text is the trimmed query.
func (q SymbolQuery) Text() string { return q.text }

// Limit is the largest number of results wanted.
func (q SymbolQuery) Limit() int { return q.limit }
