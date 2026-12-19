package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	relayapp "iworkflow/internal/modules/relay_nodes/application"
	relayerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	relaymodels "iworkflow/internal/modules/relay_nodes/domain/models"
	relayoutbound "iworkflow/internal/modules/relay_nodes/domain/ports/outbound"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// relayNodesByID is the registry the endpoints bridge reads: the nodes it holds, keyed by identifier.
type relayNodesByID struct {
	relayoutbound.NodeRepository
	nodes map[string]relaymodels.Node
	err   error
}

func (r *relayNodesByID) Get(_ context.Context, id string) (relaymodels.Node, error) {
	if r.err != nil {
		return relaymodels.Node{}, r.err
	}
	node, ok := r.nodes[id]
	if !ok {
		return relaymodels.Node{}, relayerrors.ErrNotFound
	}
	return node, nil
}

// The tasks learn the address and the pinned fingerprint of a node, and whether it may run tasks.
func TestTaskNodeEndpointsReturnsTheDialingDataOfAKnownNode(t *testing.T) {
	t.Parallel()
	ana := newRelayNodeForTest(t, "node-ana", "Ana", true)
	bob := newRelayNodeForTest(t, "node-bob", "Bob", false)
	endpoints := &taskNodeEndpoints{get: relayapp.NewGetNode(&relayNodesByID{nodes: map[string]relaymodels.Node{
		"node-ana": ana, "node-bob": bob,
	}})}

	got, found, err := endpoints.Lookup(context.Background(), "node-ana")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, tasksoutbound.NodeEndpoint{
		ID: "node-ana", Name: "Ana", Address: "10.0.0.5:7443", Fingerprint: strings.Repeat("ab", 32), Enabled: true,
	}, got)

	disabled, found, err := endpoints.Lookup(context.Background(), "node-bob")
	require.NoError(t, err)
	require.True(t, found, "a revoked node exists; the host decides it is not available")
	assert.False(t, disabled.Enabled)
}

// An unknown node is not found, and a storage failure is an error: the two are never confused.
func TestTaskNodeEndpointsSeparatesUnknownNodesFromFailures(t *testing.T) {
	t.Parallel()
	endpoints := &taskNodeEndpoints{get: relayapp.NewGetNode(&relayNodesByID{})}

	_, found, err := endpoints.Lookup(context.Background(), "missing")
	require.NoError(t, err)
	assert.False(t, found)

	failing := &taskNodeEndpoints{get: relayapp.NewGetNode(&relayNodesByID{err: errors.New("disk gone")})}
	_, _, err = failing.Lookup(context.Background(), "node-ana")
	require.Error(t, err)
}

// Without a registry the bridge finds no node, so every task stays on this PC.
func TestTaskNodeEndpointsWithoutARegistryFindsNoNode(t *testing.T) {
	t.Parallel()
	_, found, err := (&taskNodeEndpoints{}).Lookup(context.Background(), "node-ana")
	require.NoError(t, err)
	assert.False(t, found)
}
