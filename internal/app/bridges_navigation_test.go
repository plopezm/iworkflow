package app

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/irelay"
	projecttreedomain "iworkflow/internal/modules/project_tree/domain/errors"
	projecttreemodels "iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/symbols"
)

// The definitions and the imports of a task on a node come from the node, as the wire types, and a node that sends an invalid
// candidate or location is refused rather than shown.

// A definition the node ranks is answered with its rank, and the request names the worktree and the clicked file.
func TestNodeWorktreeDefinitionsComeFromTheNode(t *testing.T) {
	bridge, node, scope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
		return http.StatusOK, map[string]any{
			"definitions": []map[string]any{
				{"name": "Render", "kind": "function", "path": "app/main.go", "line": 5, "rank": "same_file"},
				{"name": "Render", "kind": "function", "path": "lib/util.go", "line": 3, "rank": "imported"},
			},
			"truncated": true,
		}
	})

	got, err := bridge.Definitions(context.Background(), scope, "Render", "app/main.go")

	require.NoError(t, err)
	same, err := projecttreemodels.NewSymbol("Render", projecttreemodels.KindFunction, "app/main.go", 5)
	require.NoError(t, err)
	imported, err := projecttreemodels.NewSymbol("Render", projecttreemodels.KindFunction, "lib/util.go", 3)
	require.NoError(t, err)
	sameDef, err := projecttreemodels.NewDefinition(same, projecttreemodels.RankSameFile)
	require.NoError(t, err)
	importedDef, err := projecttreemodels.NewDefinition(imported, projecttreemodels.RankImported)
	require.NoError(t, err)
	assert.Equal(t, []projecttreemodels.Definition{sameDef, importedDef}, got.Definitions)
	assert.True(t, got.Truncated)
	assert.Equal(t, []string{relayproto.GitWorktreeDefinitionsPath}, node.seen)
	assert.Equal(t, map[string]any{"path": "demo/task-1", "name": "Render", "file": "app/main.go"}, node.bodies[0])
}

// A candidate with a rank the module does not know, or an invalid declaration, is refused, never shown.
func TestNodeWorktreeDefinitionsRefuseAnInvalidCandidate(t *testing.T) {
	tests := map[string]map[string]any{
		"unknown rank": {"name": "Render", "kind": "function", "path": "app/main.go", "line": 5, "rank": "guessed"},
		"empty name":   {"name": "", "kind": "function", "path": "app/main.go", "line": 5, "rank": "same_file"},
		"path outside": {"name": "Render", "kind": "function", "path": "../main.go", "line": 5, "rank": "same_file"},
	}
	for name, candidate := range tests {
		t.Run(name, func(t *testing.T) {
			bridge, _, scope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
				return http.StatusOK, map[string]any{"definitions": []map[string]any{candidate}}
			})

			_, err := bridge.Definitions(context.Background(), scope, "Render", "")

			require.Error(t, err)
		})
	}
}

// The imports of a line come from the node as locations, and an invalid location is refused.
func TestNodeWorktreeImportsComeFromTheNodeAndRefuseAnInvalidLocation(t *testing.T) {
	bridge, node, scope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
		return http.StatusOK, map[string]any{"targets": []map[string]any{{"path": "lib/util.go", "line": 1}}, "truncated": false}
	})

	got, err := bridge.Imports(context.Background(), scope, "app/main.go", 3)

	require.NoError(t, err)
	want, err := projecttreemodels.NewLocation("lib/util.go", 1)
	require.NoError(t, err)
	assert.Equal(t, []projecttreemodels.Location{want}, got.Targets)
	assert.Equal(t, []string{relayproto.GitWorktreeImportsPath}, node.seen)
	assert.Equal(t, map[string]any{"path": "demo/task-1", "file": "app/main.go", "line": float64(3)}, node.bodies[0])

	bad, _, badScope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
		return http.StatusOK, map[string]any{"targets": []map[string]any{{"path": "lib/util.go", "line": 0}}}
	})
	_, err = bad.Imports(context.Background(), badScope, "app/main.go", 3)
	require.Error(t, err)
}

// An older node answers the router's plain 404 for the navigation routes, and the master asks the user to update it.
func TestNodeWorktreeOldNodeNeedsUpdateForTheNavigationRoutes(t *testing.T) {
	missing := func(string, map[string]any) (int, any) { return http.StatusNotFound, plainText("404 page not found\n") }
	bridge, _, scope := nodeBridgeFor(t, missing)

	_, definitionsErr := bridge.Definitions(context.Background(), scope, "Render", "")
	_, importsErr := bridge.Imports(context.Background(), scope, "app/main.go", 1)

	require.ErrorIs(t, definitionsErr, projecttreedomain.NodeNeedsUpdate())
	require.ErrorIs(t, importsErr, projecttreedomain.NodeNeedsUpdate())
}

// wiringNavigator is the navigation a node binary serves in these tests: it answers from a project_tree searcher, as cmd/irelay
// does, so the round trip runs the real node code.
type wiringNavigator struct {
	searcher *symbols.Searcher
}

var _ irelay.Navigator = wiringNavigator{}

func (n wiringNavigator) Definitions(ctx context.Context, root string, name string, file string) (relayproto.WorktreeDefinitionsResult, error) {
	found, err := n.searcher.Definitions(ctx, root, name, file)
	if err != nil {
		return relayproto.WorktreeDefinitionsResult{}, err
	}
	out := relayproto.WorktreeDefinitionsResult{Definitions: []relayproto.WorktreeDefinition{}, Truncated: found.Truncated}
	for _, definition := range found.Definitions {
		symbol := definition.Symbol()
		out.Definitions = append(out.Definitions, relayproto.WorktreeDefinition{Name: symbol.Name(), Kind: string(symbol.Kind()), Path: symbol.Path(), Line: symbol.Line(), Rank: definition.Rank().Wire()})
	}
	return out, nil
}

func (n wiringNavigator) Imports(ctx context.Context, root string, file string, line int) (relayproto.WorktreeImportsResult, error) {
	found, err := n.searcher.Imports(ctx, root, file, line)
	if err != nil {
		return relayproto.WorktreeImportsResult{}, err
	}
	out := relayproto.WorktreeImportsResult{Targets: []relayproto.WorktreeLocation{}, Truncated: found.Truncated}
	for _, target := range found.Targets {
		out.Targets = append(out.Targets, relayproto.WorktreeLocation{Path: target.Path(), Line: target.Line()})
	}
	return out, nil
}

// A task on a node is navigated through the real master and a real node: a click on a name finds its candidates on the node,
// a click on an import resolves to the node's file, and the references come from the node's content search.
func TestRemoteTaskNavigationRoundTripsThroughItsNode(t *testing.T) {
	ctx := context.Background()
	db := dbtest.New(t)
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	nodeRoot := resolvedDir(t, t.TempDir())
	searcher := symbols.NewSearcher(symbols.Config{})
	t.Cleanup(searcher.Close)
	address, fingerprint := startWiringNode(t, master, nodeRoot, irelay.WithNavigator(wiringNavigator{searcher: searcher}))
	registerWiringNode(t, db, address, fingerprint)
	application, worktrees := composeMaster(t, db, master)
	workspace := registerRepository(t, application)
	task := claimWorktree(t, db, application, workspace, wiringNodeID, filepath.Join(worktrees, "demo", "arregla-login"))

	folder := filepath.Join(nodeRoot, "demo", "arregla-login")
	require.NoError(t, os.MkdirAll(filepath.Join(folder, "app"), 0o750))
	require.NoError(t, os.MkdirAll(filepath.Join(folder, "lib"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "go.mod"), []byte("module demo\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.go"), []byte("package app\n\nimport \"demo/lib\"\n\nfunc Render() {}\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "lib", "util.go"), []byte("package lib\n\nfunc Render() {}\n"), 0o600))
	runGit(t, folder, "init", "-q", "-b", "main")
	runGit(t, folder, "add", "-A")
	runGit(t, folder, "-c", "user.name=iworkflow", "-c", "user.email=iworkflow@example.com", "commit", "-q", "-m", "init")
	scope := projecttreemodels.TaskScope(task.ID.UUID())

	defs, err := application.projectTree.FindDefinitions.Execute(ctx, scope, "Render", "app/main.go")
	require.NoError(t, err)
	var where []string
	for _, definition := range defs.Definitions {
		where = append(where, definition.Rank().Wire()+" "+definition.Symbol().Path())
	}
	assert.Equal(t, []string{"same_file app/main.go", "imported lib/util.go"}, where)

	imports, err := application.projectTree.ResolveImport.Execute(ctx, scope, "app/main.go", 3)
	require.NoError(t, err)
	require.Len(t, imports.Targets, 1)
	assert.Equal(t, "lib/util.go", imports.Targets[0].Path())
	assert.Equal(t, 1, imports.Targets[0].Line())

	refs, err := application.projectTree.FindReferences.Execute(ctx, scope, "Render")
	require.NoError(t, err)
	var paths []string
	for _, reference := range refs.References {
		paths = append(paths, reference.Location().Path())
	}
	assert.ElementsMatch(t, []string{"app/main.go", "lib/util.go"}, paths)
}
