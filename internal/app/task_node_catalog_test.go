package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	relayapp "iworkflow/internal/modules/relay_nodes/application"
	relaymodels "iworkflow/internal/modules/relay_nodes/domain/models"
	relayoutbound "iworkflow/internal/modules/relay_nodes/domain/ports/outbound"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// relayNodesRegistry is the registry of the relay nodes the catalog reads: the nodes it holds, or the failure it reports.
type relayNodesRegistry struct {
	relayoutbound.NodeRepository
	nodes []relaymodels.Node
	err   error
}

func (r *relayNodesRegistry) List(_ context.Context) ([]relaymodels.Node, error) {
	return r.nodes, r.err
}

func newRelayNodeForTest(t *testing.T, id string, name string, enabled bool) relaymodels.Node {
	t.Helper()
	node, err := relaymodels.NewNode(id, name, "10.0.0.5:7443", strings.Repeat("ab", 32), enabled, time.Unix(0, 0))
	require.NoError(t, err)
	return node
}

// The tasks are offered only the enabled nodes, and a disabled or unknown node is not available.
func TestTaskNodeCatalogOffersOnlyTheEnabledNodes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	registry := &relayNodesRegistry{nodes: []relaymodels.Node{
		newRelayNodeForTest(t, "node-ana", "Ana", true),
		newRelayNodeForTest(t, "node-bob", "Bob", false),
	}}
	catalog := &taskNodeCatalog{list: relayapp.NewListNodes(registry)}

	enabled, err := catalog.Enabled(ctx)
	require.NoError(t, err)
	assert.Equal(t, []tasksoutbound.NodeOption{{ID: "node-ana", Name: "Ana"}}, enabled)

	option, ok, err := catalog.Get(ctx, "node-ana")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, tasksoutbound.NodeOption{ID: "node-ana", Name: "Ana"}, option)

	_, ok, err = catalog.Get(ctx, "node-bob")
	require.NoError(t, err)
	assert.False(t, ok, "a disabled node is not available")

	_, ok, err = catalog.Get(ctx, "node-zz")
	require.NoError(t, err)
	assert.False(t, ok, "an unknown node is not available")
}

// Without a registry the catalog lists no nodes, so every task stays on this PC.
func TestTaskNodeCatalogWithoutRegistryOffersNone(t *testing.T) {
	t.Parallel()
	catalog := &taskNodeCatalog{}

	enabled, err := catalog.Enabled(context.Background())
	require.NoError(t, err)
	assert.Empty(t, enabled)

	_, ok, err := catalog.Get(context.Background(), "node-ana")
	require.NoError(t, err)
	assert.False(t, ok)
}

// A registry that cannot be read is an error, not an empty list: the form would otherwise hide nodes it cannot see.
func TestTaskNodeCatalogReportsRegistryFailure(t *testing.T) {
	t.Parallel()
	failure := errors.New("database is locked")
	catalog := &taskNodeCatalog{list: relayapp.NewListNodes(&relayNodesRegistry{err: failure})}

	_, err := catalog.Enabled(context.Background())

	require.ErrorIs(t, err, failure)
}
