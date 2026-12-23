package relay_nodes_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	nerrors "iworkflow/internal/modules/relay_nodes/domain/errors"
	"iworkflow/internal/modules/relay_nodes/domain/models"
	"iworkflow/internal/modules/relay_nodes/infrastructure/adapters/outbound/persistence"
)

const fingerprint string = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

var created time.Time = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

func node(t *testing.T, id string, name string, address string, at time.Time) models.Node {
	t.Helper()
	n, err := models.NewNode(id, name, address, fingerprint, true, at)
	require.NoError(t, err)
	return n
}

func TestRepositorySavesListsAndGetsNodesInRegistrationOrder(t *testing.T) {
	repo := persistence.NewNodeRepository(dbtest.New(t))
	ctx := context.Background()
	require.NoError(t, repo.Save(ctx, node(t, "n2", "second", "h:2", created.Add(time.Minute))))
	require.NoError(t, repo.Save(ctx, node(t, "n1", "first", "h:1", created)))

	nodes, err := repo.List(ctx)
	require.NoError(t, err)
	require.Len(t, nodes, 2)
	assert.Equal(t, "n1", nodes[0].ID())
	assert.Equal(t, "n2", nodes[1].ID())

	got, err := repo.Get(ctx, "n1")
	require.NoError(t, err)
	assert.Equal(t, "first", got.Name())
	assert.Equal(t, "h:1", got.Address())
	assert.Equal(t, fingerprint, got.Fingerprint())
	assert.True(t, got.Enabled())
	assert.True(t, created.Equal(got.CreatedAt()))
}

func TestRepositoryRejectsDuplicateNameOrAddress(t *testing.T) {
	repo := persistence.NewNodeRepository(dbtest.New(t))
	ctx := context.Background()
	require.NoError(t, repo.Save(ctx, node(t, "n1", "box", "h:1", created)))

	assert.ErrorIs(t, repo.Save(ctx, node(t, "n2", "box", "h:2", created)), nerrors.ErrDuplicate)
	assert.ErrorIs(t, repo.Save(ctx, node(t, "n3", "other", "h:1", created)), nerrors.ErrDuplicate)
	nodes, err := repo.List(ctx)
	require.NoError(t, err)
	assert.Len(t, nodes, 1)
}

func TestRepositorySetEnabledAndDeleteReportMissingNodes(t *testing.T) {
	repo := persistence.NewNodeRepository(dbtest.New(t))
	ctx := context.Background()
	require.NoError(t, repo.Save(ctx, node(t, "n1", "box", "h:1", created)))

	require.NoError(t, repo.SetEnabled(ctx, "n1", false))
	got, err := repo.Get(ctx, "n1")
	require.NoError(t, err)
	assert.False(t, got.Enabled())
	assert.ErrorIs(t, repo.SetEnabled(ctx, "missing", true), nerrors.ErrNotFound)

	require.NoError(t, repo.Delete(ctx, "n1"))
	assert.ErrorIs(t, repo.Delete(ctx, "n1"), nerrors.ErrNotFound)
	_, err = repo.Get(ctx, "n1")
	assert.ErrorIs(t, err, nerrors.ErrNotFound)
}

func TestRepositoryOrdersByRegistrationEvenWithinTheSameSecond(t *testing.T) {
	repo := persistence.NewNodeRepository(dbtest.New(t))
	ctx := context.Background()
	require.NoError(t, repo.Save(ctx, node(t, "late", "late", "h:2", created.Add(520*time.Millisecond))))
	require.NoError(t, repo.Save(ctx, node(t, "early", "early", "h:1", created.Add(500*time.Millisecond))))

	nodes, err := repo.List(ctx)

	require.NoError(t, err)
	require.Len(t, nodes, 2)
	assert.Equal(t, "early", nodes[0].ID())
	assert.Equal(t, "late", nodes[1].ID())
}
