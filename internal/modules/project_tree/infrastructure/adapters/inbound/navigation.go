//nolint:contextcheck // the use cases take the request context; the linter cannot see through the JSON helpers
package inbound

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/infrastructure/adapters/inbound/dto"
)

// Code navigation contract (T3, read by the editor of T4). Every endpoint is a GET with the query string, answers JSON and
// follows the scope convention of the other project_tree endpoints: `scope` is a workspace id or `task:<id>`, and the use
// cases check it like any other scope. Paths are `/`-separated and relative to the project root; lines and columns are 1-based.
//
//	GET /project-tree/navigate/definitions?scope=&name=&file=
//	    name  the clicked word; one word, at most 200 characters (required)
//	    file  the file the word was clicked in, relative to the root; ranks the candidates (optional)
//	    200   {"name":"Render","results":[{"name","kind","path","line","rank"}],"truncated":false}
//	          rank is one of same_file, imported, same_language, other; best first; at most 100 candidates.
//
//	GET /project-tree/navigate/references?scope=&name=
//	    200   {"name":"Render","results":[{"path","line","column","length","snippet"}],"truncated":false}
//	          a whole-word, case-sensitive content search (not indexed); at most 200 references.
//
//	GET /project-tree/navigate/imports?scope=&file=&line=
//	    file  the file that holds the import (required); line  the 1-based line where the import statement starts
//	    200   {"file","line","results":[{"path","line"}],"truncated":false}
//	          each target is a project file at line 1; an external dependency answers an empty list, not an error.
//
// Every failure answers {"error":{"code":"...","message":"..."}} with one of these statuses and codes:
//
//	400 invalid_request     a missing or malformed scope, name, file or line
//	404 not_found           the workspace or task, or the file of an import, does not exist
//	426 node_needs_update   the irelay node of the task predates the navigation routes; the message asks to update it
//	503 node_offline        the irelay node of the task cannot be reached
//	500 internal            anything else; the message is generic and the cause is logged
//
// The answers are never cached, and lists are never null.

// Codes of a failed navigation request. The client branches on the code; the message is for the user.
const (
	codeInvalidRequest  = "invalid_request"
	codeNotFound        = "not_found"
	codeNodeNeedsUpdate = "node_needs_update"
	codeNodeOffline     = "node_offline"
	codeInternal        = "internal"
)

// internalMessage is shown for a failure the user cannot act on. The cause is logged, not sent.
const internalMessage = "la navegación de código no pudo completarse"

// serveDefinitions answers the candidates of a clicked name.
func (h *Handlers) serveDefinitions(w http.ResponseWriter, r *http.Request) {
	query, err := dto.DecodeDefinitionQuery(r)
	if err != nil {
		writeNavigationError(w, err)
		return
	}
	found, err := h.uc.FindDefinitions.Execute(r.Context(), query.Scope, query.Name, query.File)
	if err != nil {
		writeNavigationError(w, err)
		return
	}
	writeNavigationJSON(w, dto.DefinitionsFrom(query.Name, found))
}

// serveReferences answers the uses of a clicked name.
func (h *Handlers) serveReferences(w http.ResponseWriter, r *http.Request) {
	query, err := dto.DecodeReferenceQuery(r)
	if err != nil {
		writeNavigationError(w, err)
		return
	}
	found, err := h.uc.FindReferences.Execute(r.Context(), query.Scope, query.Name)
	if err != nil {
		writeNavigationError(w, err)
		return
	}
	writeNavigationJSON(w, dto.ReferencesFrom(query.Name, found))
}

// serveImports answers the files the import on a line names.
func (h *Handlers) serveImports(w http.ResponseWriter, r *http.Request) {
	query, err := dto.DecodeImportQuery(r)
	if err != nil {
		writeNavigationError(w, err)
		return
	}
	found, err := h.uc.ResolveImport.Execute(r.Context(), query.Scope, query.File, query.Line)
	if err != nil {
		writeNavigationError(w, err)
		return
	}
	writeNavigationJSON(w, dto.ImportsFrom(query.File, query.Line, found))
}

// writeNavigationJSON answers 200 with body as JSON, never cached.
func writeNavigationJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(body) //nolint:errcheck // the client may be gone
}

// writeNavigationError answers the failure as a JSON error with the status and code of its kind.
func writeNavigationError(w http.ResponseWriter, err error) {
	status, code, message := navigationFailure(err)
	if code == codeInternal {
		slog.Error("code navigation failed", "error", err)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(dto.ErrorJSON{Error: dto.ErrorBodyJSON{Code: code, Message: message}}) //nolint:errcheck // the client may be gone
}

// navigationFailure maps a failure to its status, its code and the message the client shows. A node that predates a route is
// 426, asking for the update; an offline node is 503. Failures the user cannot act on are generic, and their cause is logged.
func navigationFailure(err error) (int, string, string) {
	switch {
	case errors.Is(err, treeerrors.NodeNeedsUpdate()):
		return http.StatusUpgradeRequired, codeNodeNeedsUpdate, err.Error()
	case errors.Is(err, treeerrors.NodeOffline()):
		return http.StatusServiceUnavailable, codeNodeOffline, err.Error()
	case errors.Is(err, treeerrors.WorkspaceNotFound()), errors.Is(err, treeerrors.PathNotFound("")):
		return http.StatusNotFound, codeNotFound, err.Error()
	case errors.Is(err, treeerrors.InvalidRequest("")), errors.Is(err, treeerrors.InvalidPath("")), errors.Is(err, treeerrors.InvalidSearch("")):
		return http.StatusBadRequest, codeInvalidRequest, err.Error()
	default:
		return http.StatusInternalServerError, codeInternal, internalMessage
	}
}
