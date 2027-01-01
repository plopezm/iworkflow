package irelay

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// fakeNavigator is the navigation of the node in these tests: it records each call and answers what the test sets.
type fakeNavigator struct {
	mu          sync.Mutex
	roots       []string
	definitions []string
	imports     []string
	defAnswer   relayproto.WorktreeDefinitionsResult
	impAnswer   relayproto.WorktreeImportsResult
}

func (f *fakeNavigator) Definitions(_ context.Context, root string, name string, file string) (relayproto.WorktreeDefinitionsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.roots = append(f.roots, root)
	f.definitions = append(f.definitions, name+"|"+file)
	return f.defAnswer, nil
}

func (f *fakeNavigator) Imports(_ context.Context, root string, file string, line int) (relayproto.WorktreeImportsResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.roots = append(f.roots, root)
	f.imports = append(f.imports, fmt.Sprintf("%s:%d", file, line))
	return f.impAnswer, nil
}

// navigationNodeWith starts a node whose navigation is nav, with the live worktree of liveWorktree.
func navigationNodeWith(t *testing.T, nav Navigator) gitNode {
	t.Helper()
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	root := realDir(t)
	roots, err := NewRoots([]string{root})
	require.NoError(t, err)
	url, _ := startNodeWithLogger(t, node, master.Fingerprint, roots, DefaultLimits(), NewEventHub(discardLogger()), discardLogger(), WithNavigator(nav))
	n := gitNode{url: url, root: root, client: relayproto.NewClient(master, node.Fingerprint)}
	liveWorktreeOn(t, n, "v1")
	return n
}

// The definitions route runs on the worktree folder and answers what the navigation resolved, in its order.
func TestDefinitionsRouteAnswersTheNavigationOfTheWorktree(t *testing.T) {
	want := relayproto.WorktreeDefinitionsResult{Definitions: []relayproto.WorktreeDefinition{
		{Name: "Render", Kind: "function", Path: "app/main.go", Line: 5, Rank: "same_file"},
		{Name: "Render", Kind: "function", Path: "lib/util.go", Line: 3, Rank: "imported"},
	}}
	nav := &fakeNavigator{defAnswer: want}
	node := navigationNodeWith(t, nav)

	got, err := relayproto.WorktreeDefinitions(t.Context(), node.client, node.url, relayproto.WorktreeDefinitionsRequest{Path: livePath, Name: "Render", File: "app/main.go"})

	require.NoError(t, err)
	assert.Equal(t, want, got)
	require.Len(t, nav.roots, 1)
	wantRoot, err := filepath.EvalSymlinks(node.worktree(livePath))
	require.NoError(t, err)
	gotRoot, err := filepath.EvalSymlinks(nav.roots[0])
	require.NoError(t, err)
	assert.Equal(t, wantRoot, gotRoot, "the navigation runs on the task worktree, not the node root")
	assert.Equal(t, []string{"Render|app/main.go"}, nav.definitions)
}

// The imports route answers the files of the import on the line the master asks for.
func TestImportsRouteAnswersTheFilesOfTheImport(t *testing.T) {
	want := relayproto.WorktreeImportsResult{Targets: []relayproto.WorktreeLocation{{Path: "lib/util.go", Line: 1}}}
	nav := &fakeNavigator{impAnswer: want}
	node := navigationNodeWith(t, nav)

	got, err := relayproto.WorktreeImports(t.Context(), node.client, node.url, relayproto.WorktreeImportsRequest{Path: livePath, File: "app/main.go", Line: 5})

	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Equal(t, []string{"app/main.go:5"}, nav.imports)
}

// A navigation answer with no candidate is an empty list, never null.
func TestNavigationRoutesAnswerEmptyListsNotNull(t *testing.T) {
	node := navigationNodeWith(t, &fakeNavigator{})

	defs, err := relayproto.WorktreeDefinitions(t.Context(), node.client, node.url, relayproto.WorktreeDefinitionsRequest{Path: livePath, Name: "Nothing"})
	require.NoError(t, err)
	assert.NotNil(t, defs.Definitions)

	imports, err := relayproto.WorktreeImports(t.Context(), node.client, node.url, relayproto.WorktreeImportsRequest{Path: livePath, File: "app/main.go", Line: 1})
	require.NoError(t, err)
	assert.NotNil(t, imports.Targets)
}

// A request the node cannot answer is refused before the navigation is asked.
func TestNavigationRoutesRefuseInvalidRequestsBeforeTheNavigation(t *testing.T) {
	nav := &fakeNavigator{}
	node := navigationNodeWith(t, nav)
	definitions := map[string]relayproto.WorktreeDefinitionsRequest{
		"empty name":        {Path: livePath, Name: "   "},
		"two words":         {Path: livePath, Name: "Render Page"},
		"name too long":     {Path: livePath, Name: strings.Repeat("a", relayproto.MaxSymbolQueryLength+1)},
		"file outside":      {Path: livePath, Name: "Render", File: "../secret.go"},
		"file absolute":     {Path: livePath, Name: "Render", File: "/etc/passwd"},
		"file with a slash": {Path: livePath, Name: "Render", File: "app//main.go"},
	}
	for name, in := range definitions {
		t.Run("definitions "+name, func(t *testing.T) {
			_, err := relayproto.WorktreeDefinitions(t.Context(), node.client, node.url, in)

			refusedWith(t, err, http.StatusBadRequest, relayproto.CodeInvalidRequest)
		})
	}
	imports := map[string]relayproto.WorktreeImportsRequest{
		"line zero":    {Path: livePath, File: "app/main.go", Line: 0},
		"file missing": {Path: livePath, Line: 1},
		"file outside": {Path: livePath, File: "../x.go", Line: 1},
	}
	for name, in := range imports {
		t.Run("imports "+name, func(t *testing.T) {
			_, err := relayproto.WorktreeImports(t.Context(), node.client, node.url, in)

			refusedWith(t, err, http.StatusBadRequest, relayproto.CodeInvalidRequest)
		})
	}
	assert.Empty(t, nav.definitions)
	assert.Empty(t, nav.imports)
}

// A node without a navigation does not serve the routes: the master sees the missing route an old node gives.
func TestNavigationRoutesAreMissingOnANodeWithoutANavigation(t *testing.T) {
	node := startGitNode(t)
	liveWorktreeOn(t, node, "v1")

	_, err := relayproto.WorktreeDefinitions(t.Context(), node.client, node.url, relayproto.WorktreeDefinitionsRequest{Path: livePath, Name: "Render"})
	require.Error(t, err)
	assert.True(t, relayproto.IsRouteMissing(err))

	_, err = relayproto.WorktreeImports(t.Context(), node.client, node.url, relayproto.WorktreeImportsRequest{Path: livePath, File: "app/main.go", Line: 1})
	require.Error(t, err)
	assert.True(t, relayproto.IsRouteMissing(err))
}
