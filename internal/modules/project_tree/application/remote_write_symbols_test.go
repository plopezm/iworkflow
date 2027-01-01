package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/application"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// symbolSpy is the local symbol index: every search is recorded as "symbols.search(<root>,<text>,<limit>)".
type symbolSpy struct {
	log     *callLog
	symbols []models.Symbol
}

var _ outbound.SymbolSearchPort = symbolSpy{}

func (s symbolSpy) Search(_ context.Context, root string, query models.SymbolQuery) ([]models.Symbol, error) {
	s.log.add("symbols.search(%s,%s,%d)", root, query.Text(), query.Limit())
	return s.symbols, nil
}

// A save of a node root goes to the node with the version the editor loaded and the version the user chose to overwrite;
// this PC is never written.
func TestSaveOnANodeRootGoesToTheNodeWithItsVersions(t *testing.T) {
	log := &callLog{}
	node := &nodeSpy{log: log}
	roots := &fakeWorkspaceRoots{root: nodeRoot()}

	err := application.NewWriteProjectFile(roots, localSpy{log: log}, node).Execute(context.Background(), nodeScope(), "app/a.txt", "x", "v1", "v2")

	require.NoError(t, err)
	assert.Equal(t, []string{"node.write(task:" + nodeTask.ID().String() + ",app/a.txt,v1,v2)"}, log.calls)
}

// A conflict the node reports is the conflict of a local save, with the version on disk as its detail.
func TestSaveOnANodeRootReturnsTheNodeConflict(t *testing.T) {
	log := &callLog{}
	node := &nodeSpy{log: log, err: treeerrors.FileConflict("disk")}
	roots := &fakeWorkspaceRoots{root: nodeRoot()}

	err := application.NewWriteProjectFile(roots, localSpy{log: log}, node).Execute(context.Background(), nodeScope(), "a.txt", "x", "v1", "")

	require.ErrorIs(t, err, treeerrors.FileConflict(""))
	var conflict treeerrors.Error
	require.ErrorAs(t, err, &conflict)
	assert.Equal(t, "disk", conflict.Detail())
}

// A path the module refuses is refused before the node is asked.
func TestSaveOnANodeRootRefusesBadPathsBeforeTheNode(t *testing.T) {
	for _, relative := range []string{"", "../a.txt", "/abs.txt"} {
		log := &callLog{}
		node := &nodeSpy{log: log}
		roots := &fakeWorkspaceRoots{root: nodeRoot()}

		err := application.NewWriteProjectFile(roots, localSpy{log: log}, node).Execute(context.Background(), nodeScope(), relative, "x", "v1", "")

		require.Error(t, err, relative)
		assert.Empty(t, log.calls, relative)
	}
}

// Without a node reader a save of a node root fails: nothing falls back to this PC.
func TestSaveOnANodeRootWithoutANodeFails(t *testing.T) {
	log := &callLog{}
	roots := &fakeWorkspaceRoots{root: nodeRoot()}

	err := application.NewWriteProjectFile(roots, localSpy{log: log}, nil).Execute(context.Background(), nodeScope(), "a.txt", "x", "v1", "")

	require.ErrorIs(t, err, treeerrors.WorkspaceLookup(""))
	assert.Empty(t, log.calls)
}

// A symbol search of a local root uses the local index on the root folder, and never the node.
func TestSearchSymbolsOfALocalRootUsesTheLocalIndex(t *testing.T) {
	log := &callLog{}
	node := &nodeSpy{log: log}
	roots := &fakeWorkspaceRoots{root: workspaceRoot()}

	got, err := application.NewSearchProjectSymbols(roots, symbolSpy{log: log}, node).Execute(context.Background(), anyScope(), " render ", 5)

	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Equal(t, []string{"symbols.search(/tmp/demo,render,5)"}, log.calls)
}

// A symbol search of a node root is answered by the node, and the local index never sees the root.
func TestSearchSymbolsOfANodeRootAsksTheNode(t *testing.T) {
	log := &callLog{}
	want := []models.Symbol{mustSymbol(t, "Render", "app/main.go", 3)}
	node := &nodeSpy{log: log, symbols: want}
	roots := &fakeWorkspaceRoots{root: nodeRoot()}

	got, err := application.NewSearchProjectSymbols(roots, symbolSpy{log: log}, node).Execute(context.Background(), nodeScope(), "rend", 5)

	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Equal(t, []string{"node.symbols(task:" + nodeTask.ID().String() + ",rend,5)"}, log.calls)
}

// A blank or oversized query is refused before any index is asked.
func TestSearchSymbolsRefusesAnInvalidQueryBeforeAnyIndex(t *testing.T) {
	log := &callLog{}
	node := &nodeSpy{log: log}
	roots := &fakeWorkspaceRoots{root: nodeRoot()}

	_, err := application.NewSearchProjectSymbols(roots, symbolSpy{log: log}, node).Execute(context.Background(), nodeScope(), "   ", 5)

	require.ErrorIs(t, err, treeerrors.InvalidSearch(""))
	assert.Empty(t, log.calls)
}

// A node root with no node reader is refused, and the local index is not used for it.
func TestSearchSymbolsOfANodeRootWithoutANodeFails(t *testing.T) {
	log := &callLog{}
	roots := &fakeWorkspaceRoots{root: nodeRoot()}

	_, err := application.NewSearchProjectSymbols(roots, symbolSpy{log: log}, nil).Execute(context.Background(), nodeScope(), "rend", 5)

	require.ErrorIs(t, err, treeerrors.WorkspaceLookup(""))
	assert.Empty(t, log.calls)
}

// mustSymbol builds a symbol of the function kind, failing the test when it is invalid.
func mustSymbol(t *testing.T, name string, path string, line int) models.Symbol {
	t.Helper()
	symbol, err := models.NewSymbol(name, models.KindFunction, path, line)
	require.NoError(t, err)
	return symbol
}

// A save of more than the editable size is refused on this PC before the node is asked, as a local save refuses it.
func TestSaveOnANodeRootRefusesContentOverTheCapBeforeTheNode(t *testing.T) {
	log := &callLog{}
	node := &nodeSpy{log: log}
	roots := &fakeWorkspaceRoots{root: nodeRoot()}
	big := strings.Repeat("a", int(application.MaxNodeWriteBytes)+1)

	err := application.NewWriteProjectFile(roots, localSpy{log: log}, node).Execute(context.Background(), nodeScope(), "a.txt", big, "v1", "")

	require.ErrorIs(t, err, treeerrors.FileTooLarge(""))
	assert.Empty(t, log.calls)
}
