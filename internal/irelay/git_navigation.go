package irelay

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"iworkflow/internal/core/relayproto"
)

// The code navigation routes of a task worktree: the candidates of a go-to-definition and the files an import names. The node
// checks the request with the rules of the local navigation, then asks the navigator for the folder of the worktree. The
// navigator never sees a path outside that folder, and a file it names is a relative `/`-separated path.

// Navigator resolves the code navigation of a task worktree. The composition root of the node binds the project_tree
// navigation to it, so this package never imports a module. A node built without a navigator does not serve the routes.
type Navigator interface {
	// Definitions returns the declarations under root whose name is exactly name, ranked for a click in file (which may be empty).
	Definitions(ctx context.Context, root string, name string, file string) (relayproto.WorktreeDefinitionsResult, error)
	// Imports returns the files the import on line of file resolves to under root.
	Imports(ctx context.Context, root string, file string, line int) (relayproto.WorktreeImportsResult, error)
}

// worktreeDefinitions answers the candidates of a name in a task worktree.
func (h *GitHandler) worktreeDefinitions(w http.ResponseWriter, r *http.Request) {
	result, err := h.definitionsOf(r)
	h.answer(w, r, result, err)
}

// definitionsOf checks the request, then asks the navigator. A refused request never reaches the navigator.
func (h *GitHandler) definitionsOf(r *http.Request) (relayproto.WorktreeDefinitionsResult, error) {
	var req relayproto.WorktreeDefinitionsRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.WorktreeDefinitionsResult{}, err
	}
	name := strings.TrimSpace(req.Name)
	if err := checkNavigationName(name); err != nil {
		return relayproto.WorktreeDefinitionsResult{}, err
	}
	if req.File != "" && !isRelativeFile(req.File) {
		return relayproto.WorktreeDefinitionsResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the file of the definition is not a relative path")
	}
	folder, err := h.worktreeFolder(req.Path)
	if err != nil {
		return relayproto.WorktreeDefinitionsResult{}, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.limits.GitTimeout)
	defer cancel()
	found, err := h.navigator.Definitions(ctx, folder, name, req.File)
	if err != nil {
		return relayproto.WorktreeDefinitionsResult{}, fmt.Errorf("find the definitions of %s in %s: %w", name, req.Path, err)
	}
	if found.Definitions == nil {
		found.Definitions = []relayproto.WorktreeDefinition{}
	}
	return found, nil
}

// worktreeImports answers the files the import on a line of a task worktree names.
func (h *GitHandler) worktreeImports(w http.ResponseWriter, r *http.Request) {
	result, err := h.importsOf(r)
	h.answer(w, r, result, err)
}

// importsOf checks the request, then asks the navigator. A refused request never reaches the navigator.
func (h *GitHandler) importsOf(r *http.Request) (relayproto.WorktreeImportsResult, error) {
	var req relayproto.WorktreeImportsRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.WorktreeImportsResult{}, err
	}
	if !isRelativeFile(req.File) {
		return relayproto.WorktreeImportsResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the file of the import is not a relative path")
	}
	if req.Line < 1 {
		return relayproto.WorktreeImportsResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the line of the import must be 1 or greater")
	}
	folder, err := h.worktreeFolder(req.Path)
	if err != nil {
		return relayproto.WorktreeImportsResult{}, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.limits.GitTimeout)
	defer cancel()
	found, err := h.navigator.Imports(ctx, folder, req.File, req.Line)
	if err != nil {
		return relayproto.WorktreeImportsResult{}, fmt.Errorf("resolve the import of %s:%d in %s: %w", req.File, req.Line, req.Path, err)
	}
	if found.Targets == nil {
		found.Targets = []relayproto.WorktreeLocation{}
	}
	return found, nil
}

// checkNavigationName refuses a name that is empty, longer than the symbol limit, or more than one word, as the local
// navigation does.
func checkNavigationName(name string) error {
	if name == "" {
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the name to navigate is empty")
	}
	if utf8.RuneCountInString(name) > relayproto.MaxSymbolQueryLength {
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the name to navigate is longer than %d characters", relayproto.MaxSymbolQueryLength)
	}
	if strings.ContainsFunc(name, unicode.IsSpace) {
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the name to navigate must be one word")
	}
	return nil
}

// isRelativeFile reports whether file is a plain relative `/`-separated path: not empty, not absolute, with no empty, `.` or
// `..` segment and no backslash.
func isRelativeFile(file string) bool {
	if file == "" || strings.ContainsRune(file, '\\') || strings.HasPrefix(file, "/") {
		return false
	}
	for _, segment := range strings.Split(file, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return path.Clean(file) == file
}
