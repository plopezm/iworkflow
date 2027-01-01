package dto

import (
	"net/http"
	"strconv"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
)

// DefinitionQuery is a go-to-definition request: the scope, the clicked name and the file it was clicked in (optional).
type DefinitionQuery struct {
	Scope models.ProjectScope
	Name  string
	File  string
}

// DecodeDefinitionQuery reads `scope`, `name` and `file` of a go-to-definition request.
func DecodeDefinitionQuery(r *http.Request) (DefinitionQuery, error) {
	scope, err := navigationScope(r)
	if err != nil {
		return DefinitionQuery{}, err
	}
	return DefinitionQuery{Scope: scope, Name: r.FormValue("name"), File: r.FormValue("file")}, nil
}

// ReferenceQuery is a find-references request: the scope and the clicked name.
type ReferenceQuery struct {
	Scope models.ProjectScope
	Name  string
}

// DecodeReferenceQuery reads `scope` and `name` of a find-references request.
func DecodeReferenceQuery(r *http.Request) (ReferenceQuery, error) {
	scope, err := navigationScope(r)
	if err != nil {
		return ReferenceQuery{}, err
	}
	return ReferenceQuery{Scope: scope, Name: r.FormValue("name")}, nil
}

// ImportQuery is an import-resolution request: the scope, the file and the 1-based line of the import.
type ImportQuery struct {
	Scope models.ProjectScope
	File  string
	Line  int
}

// DecodeImportQuery reads `scope`, `file` and `line` of an import-resolution request. The line must be a number.
func DecodeImportQuery(r *http.Request) (ImportQuery, error) {
	scope, err := navigationScope(r)
	if err != nil {
		return ImportQuery{}, err
	}
	line, err := strconv.Atoi(r.FormValue("line"))
	if err != nil {
		return ImportQuery{}, treeerrors.InvalidRequest("la línea debe ser un número") //nolint:wrapcheck // domain error, text shown to the user
	}
	return ImportQuery{Scope: scope, File: r.FormValue("file"), Line: line}, nil
}

// navigationScope reads the scope of a navigation request as the other project_tree endpoints do.
func navigationScope(r *http.Request) (models.ProjectScope, error) {
	scope, err := ParseScope(r.FormValue("scope"))
	if err != nil {
		return models.ProjectScope{}, treeerrors.InvalidRequest("el ámbito no es válido") //nolint:wrapcheck // domain error, text shown to the user
	}
	return scope, nil
}
