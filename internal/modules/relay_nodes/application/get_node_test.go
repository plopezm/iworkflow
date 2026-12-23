package application

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	"iworkflow/internal/modules/relay_nodes/domain/models"
)

// GetNode returns the stored node with its address, pinned fingerprint and enabled flag, so the tasks can dial it.
func TestGetNodeReturnsTheStoredNode(t *testing.T) {
	node, err := models.NewNode("node-ana", "Ana", "10.0.0.5:7443", goodFingerprint, false, testNow)
	require.NoError(t, err)
	repo := &memoryRepo{nodes: []models.Node{node}}

	got, err := NewGetNode(repo).Execute(context.Background(), "node-ana")

	require.NoError(t, err)
	assert.Equal(t, "10.0.0.5:7443", got.Address())
	assert.Equal(t, goodFingerprint, got.Fingerprint())
	assert.False(t, got.Enabled(), "a revoked node is returned as disabled, never hidden")
}

// An unknown node is reported as not found, so the caller can tell it from a storage failure.
func TestGetNodeReportsAnUnknownNodeAsNotFound(t *testing.T) {
	_, err := NewGetNode(&memoryRepo{}).Execute(context.Background(), "missing")

	assert.True(t, errors.Is(err, nerrors.ErrNotFound))
}
