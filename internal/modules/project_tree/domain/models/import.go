package models

import (
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidImport is wrapped by NewImport when a field breaks the import invariants.
var ErrInvalidImport = errors.New("invalid import")

// Import is one module, package or file that a source file refers to: a Go import, a JavaScript module
// specifier, a Python or Java import, a Dart import, export or part, or a Rust use or mod. Target is the text as
// written in the file, without quotes. Line is 1-based. Path is the importing file, relative to the project root.
type Import struct {
	path   string
	target string
	line   int
}

// NewImport validates the fields: the target is not blank, the path is a plain relative file path and line is at
// least 1.
func NewImport(path string, target string, line int) (Import, error) {
	if strings.TrimSpace(target) == "" {
		return Import{}, fmt.Errorf("%w: empty target", ErrInvalidImport)
	}
	if path == "" || ValidateRelative(path) != nil {
		return Import{}, fmt.Errorf("%w: path %q is not a relative file path", ErrInvalidImport, path)
	}
	if line < 1 {
		return Import{}, fmt.Errorf("%w: line %d is below 1", ErrInvalidImport, line)
	}
	return Import{path: path, target: target, line: line}, nil
}

// Path is the importing file, relative to the project root, with `/` separators.
func (i Import) Path() string { return i.path }

// Target is the module, package or file the import names, as the source writes it.
func (i Import) Target() string { return i.target }

// Line is the 1-based line of the import.
func (i Import) Line() int { return i.line }
