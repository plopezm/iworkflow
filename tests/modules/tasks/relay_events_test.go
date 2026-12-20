package tasks_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
)

// The master opens the event stream of a node the pinned channel reaches, and the stream ends when the master closes it.
func TestRelayRemoteOpensTheEventStreamOfANode(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	endpoint, _ := startRelayNode(t, master, true)
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, localWorktreeFor(t, worktrees))

	stream, err := remote.Events(context.Background(), endpoint.ID)
	require.NoError(t, err)
	require.NoError(t, stream.Close())
	_, err = stream.Next()
	assert.Error(t, err, "a stream the master closed yields no more events")
}
