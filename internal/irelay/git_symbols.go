package irelay

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"iworkflow/internal/core/relayproto"
)

// The symbol route of a task worktree. The node validates the query with the limits of the local search, then asks the
// symbol index for the folder of the worktree. The index never sees a path outside that folder.

// worktreeSymbols answers one symbol search of a task worktree.
func (h *GitHandler) worktreeSymbols(w http.ResponseWriter, r *http.Request) {
	result, err := h.symbolsOf(r)
	h.answer(w, r, result, err)
}

// symbolsOf checks the query and the folder, then searches the worktree. A refused query never reaches the index.
func (h *GitHandler) symbolsOf(r *http.Request) (relayproto.WorktreeSymbolsResult, error) {
	var req relayproto.WorktreeSymbolsRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.WorktreeSymbolsResult{}, err
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return relayproto.WorktreeSymbolsResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the symbol query is empty")
	}
	if utf8.RuneCountInString(text) > relayproto.MaxSymbolQueryLength {
		return relayproto.WorktreeSymbolsResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the symbol query is longer than %d characters", relayproto.MaxSymbolQueryLength)
	}
	if req.Limit < 1 || req.Limit > relayproto.MaxSymbolResults {
		return relayproto.WorktreeSymbolsResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the symbol limit must be between 1 and %d", relayproto.MaxSymbolResults)
	}
	folder, err := h.worktreeFolder(req.Path)
	if err != nil {
		return relayproto.WorktreeSymbolsResult{}, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.limits.GitTimeout)
	defer cancel()
	found, err := h.symbols.Search(ctx, folder, text, req.Limit)
	if err != nil {
		return relayproto.WorktreeSymbolsResult{}, fmt.Errorf("search the symbols of %s: %w", req.Path, err)
	}
	if found == nil {
		found = []relayproto.WorktreeSymbol{}
	}
	return relayproto.WorktreeSymbolsResult{Symbols: found}, nil
}
