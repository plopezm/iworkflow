package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	projecttreeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	projecttreemodels "iworkflow/internal/modules/project_tree/domain/models"
)

// A save of a task file goes to its node with the versions the editor sent, and the node's answer of success is no error.
func TestNodeWorktreeWritesTheFileOnItsNode(t *testing.T) {
	bridge, node, scope := nodeBridgeFor(t, func(route string, body map[string]any) (int, any) {
		return http.StatusOK, map[string]any{"conflict": false}
	})

	err := bridge.WriteFile(context.Background(), scope, "app/main.go", "package app", "v1", "")

	require.NoError(t, err)
	assert.Equal(t, []string{relayproto.GitWorktreeWritePath}, node.seen)
	assert.Equal(t, map[string]any{"path": "demo/task-1", "file": "app/main.go", "content": "package app", "version": "v1"}, node.bodies[0])
}

// A file the node reports as changed is the module's conflict, carrying the version on the node so the editor can offer to
// overwrite it.
func TestNodeWorktreeWriteConflictIsTheModuleConflictWithTheNodeVersion(t *testing.T) {
	bridge, _, scope := nodeBridgeFor(t, func(route string, body map[string]any) (int, any) {
		return http.StatusOK, map[string]any{"conflict": true, "version": "disk-version"}
	})

	err := bridge.WriteFile(context.Background(), scope, "a.txt", "x", "v1", "")

	require.ErrorIs(t, err, projecttreeerrors.FileConflict(""))
	var conflict projecttreeerrors.Error
	require.ErrorAs(t, err, &conflict)
	assert.Equal(t, "disk-version", conflict.Detail())
}

// A node that refuses the save with its own code is refused with the module's error for that code.
func TestNodeWorktreeWriteMapsTheRefusalsOfTheNode(t *testing.T) {
	cases := map[relayproto.ErrorCode]error{
		relayproto.CodeFileTooLarge: projecttreeerrors.FileTooLarge("a.txt"),
		relayproto.CodeNotFound:     projecttreeerrors.PathNotFound("a.txt"),
		relayproto.CodeOutsideRoots: projecttreeerrors.PathOutsideRoot("a.txt"),
	}
	for code, want := range cases {
		t.Run(string(code), func(t *testing.T) {
			bridge, _, scope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
				return http.StatusBadRequest, map[string]any{"code": code, "message": "refused"}
			})

			err := bridge.WriteFile(context.Background(), scope, "a.txt", "x", "v1", "")

			require.ErrorIs(t, err, want)
		})
	}
}

// An older node answers the router's plain 404 for a route it does not know. Every route of the node reports that as
// "needs an update", for reads and writes alike, instead of a generic failure.
func TestNodeWorktreeOldNodeNeedsUpdateForEveryNewRoute(t *testing.T) {
	missing := func(string, map[string]any) (int, any) { return http.StatusNotFound, plainText("404 page not found\n") }
	bridge, _, scope := nodeBridgeFor(t, missing)

	_, readErr := bridge.ReadFile(context.Background(), scope, "a.txt")
	writeErr := bridge.WriteFile(context.Background(), scope, "a.txt", "x", "v1", "")
	_, symbolsErr := bridge.SearchSymbols(context.Background(), scope, mustQuery(t, "rend", 5))

	require.ErrorIs(t, readErr, projecttreeerrors.NodeNeedsUpdate())
	require.ErrorIs(t, writeErr, projecttreeerrors.NodeNeedsUpdate())
	require.ErrorIs(t, symbolsErr, projecttreeerrors.NodeNeedsUpdate())
}

// A symbol search asks the node with the text and the limit, and answers the declarations as the node sent them.
func TestNodeWorktreeSymbolsComeFromTheNode(t *testing.T) {
	bridge, node, scope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
		return http.StatusOK, map[string]any{"symbols": []map[string]any{
			{"name": "Render", "kind": "function", "path": "app/main.go", "line": 3},
		}}
	})

	got, err := bridge.SearchSymbols(context.Background(), scope, mustQuery(t, "rend", 5))

	require.NoError(t, err)
	want, err := projecttreemodels.NewSymbol("Render", projecttreemodels.KindFunction, "app/main.go", 3)
	require.NoError(t, err)
	assert.Equal(t, []projecttreemodels.Symbol{want}, got)
	assert.Equal(t, []string{relayproto.GitWorktreeSymbolsPath}, node.seen)
	assert.Equal(t, map[string]any{"path": "demo/task-1", "text": "rend", "limit": float64(5)}, node.bodies[0])
}

// A declaration the node sends without a valid name or line is refused, not shown as a result.
func TestNodeWorktreeSymbolsRefuseAnInvalidDeclaration(t *testing.T) {
	bridge, _, scope := nodeBridgeFor(t, func(string, map[string]any) (int, any) {
		return http.StatusOK, map[string]any{"symbols": []map[string]any{
			{"name": "", "kind": "function", "path": "app/main.go", "line": 3},
		}}
	})

	_, err := bridge.SearchSymbols(context.Background(), scope, mustQuery(t, "rend", 5))

	require.Error(t, err)
}

// mustQuery builds a symbol query, failing the test when it is invalid.
func mustQuery(t *testing.T, text string, limit int) projecttreemodels.SymbolQuery {
	t.Helper()
	query, err := projecttreemodels.NewSymbolQuery(text, limit)
	require.NoError(t, err)
	return query
}
