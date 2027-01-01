package irelay

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// fakeSymbols is the symbol index of the node in these tests: it records every search and answers what the test set.
type fakeSymbols struct {
	mu      sync.Mutex
	roots   []string
	queries []string
	limits  []int
	answer  []relayproto.WorktreeSymbol
}

func (f *fakeSymbols) Search(_ context.Context, root string, text string, limit int) ([]relayproto.WorktreeSymbol, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.roots = append(f.roots, root)
	f.queries = append(f.queries, text)
	f.limits = append(f.limits, limit)
	return f.answer, nil
}

// symbolNodeWith starts a node whose symbol index is index, with the live worktree of liveWorktree.
func symbolNodeWith(t *testing.T, index SymbolIndex) gitNode {
	t.Helper()
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	root := realDir(t)
	roots, err := NewRoots([]string{root})
	require.NoError(t, err)
	url, _ := startNodeWithLogger(t, node, master.Fingerprint, roots, DefaultLimits(), NewEventHub(discardLogger()), discardLogger(), WithSymbolIndex(index))
	n := gitNode{url: url, root: root, client: relayproto.NewClient(master, node.Fingerprint)}
	liveWorktreeOn(t, n, "v1")
	return n
}

// searchSymbols asks the node for the declarations of the live worktree whose names match text.
func searchSymbols(t *testing.T, node gitNode, text string, limit int) (relayproto.WorktreeSymbolsResult, error) {
	t.Helper()
	return relayproto.WorktreeSymbols(t.Context(), node.client, node.url, relayproto.WorktreeSymbolsRequest{Path: livePath, Text: text, Limit: limit})
}

// The symbol search runs on the worktree folder and answers what the index found, in the index's order.
func TestSymbolsSearchTheWorktreeAndAnswerTheIndex(t *testing.T) {
	index := &fakeSymbols{answer: []relayproto.WorktreeSymbol{{Name: "Render", Kind: "function", Path: "app/main.go", Line: 3}}}
	node := symbolNodeWith(t, index)

	result, err := searchSymbols(t, node, "rend", 5)

	require.NoError(t, err)
	assert.Equal(t, []relayproto.WorktreeSymbol{{Name: "Render", Kind: "function", Path: "app/main.go", Line: 3}}, result.Symbols)
	require.Len(t, index.roots, 1)
	want, err := filepath.EvalSymlinks(node.worktree(livePath))
	require.NoError(t, err)
	got, err := filepath.EvalSymlinks(index.roots[0])
	require.NoError(t, err)
	assert.Equal(t, want, got, "the index searches the task worktree, not the node root")
	assert.Equal(t, []string{"rend"}, index.queries)
	assert.Equal(t, []int{5}, index.limits)
}

// A query that is empty, too long or asks for an impossible number of results is refused before the index is asked.
func TestSymbolsRefuseInvalidQueriesBeforeTheIndex(t *testing.T) {
	index := &fakeSymbols{}
	node := symbolNodeWith(t, index)
	cases := map[string]struct {
		text  string
		limit int
	}{
		"empty text":          {text: "", limit: 5},
		"blank text":          {text: "   ", limit: 5},
		"text too long":       {text: strings.Repeat("a", relayproto.MaxSymbolQueryLength+1), limit: 5},
		"multibyte text long": {text: strings.Repeat("é", relayproto.MaxSymbolQueryLength+1), limit: 5},
		"zero limit":          {text: "x", limit: 0},
		"limit over cap":      {text: "x", limit: relayproto.MaxSymbolResults + 1},
		"negative limit":      {text: "x", limit: -1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := searchSymbols(t, node, tc.text, tc.limit)

			refusedWith(t, err, http.StatusBadRequest, relayproto.CodeInvalidRequest)
		})
	}
	assert.Empty(t, index.queries, "no refused query reaches the index")
}

// A folder that is not a worktree of the node is never searched.
func TestSymbolsRefuseAFolderThatIsNotAWorktree(t *testing.T) {
	index := &fakeSymbols{}
	node := symbolNodeWith(t, index)

	_, err := relayproto.WorktreeSymbols(t.Context(), node.client, node.url, relayproto.WorktreeSymbolsRequest{Path: "worktrees/demo/nope", Text: "x", Limit: 5})

	refusedWith(t, err, http.StatusNotFound, relayproto.CodeInvalidPath)
	assert.Empty(t, index.queries)
}

// A node without a symbol index does not serve the route: the master sees the same missing route an old node gives.
func TestSymbolsRouteIsMissingOnANodeWithoutAnIndex(t *testing.T) {
	node := startGitNode(t)
	liveWorktreeOn(t, node, "v1")

	_, err := searchSymbols(t, node, "x", 5)

	require.Error(t, err)
	assert.True(t, relayproto.IsRouteMissing(err), "a node without the route answers a missing route")
}
