package host_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
)

// dirtyWorktree answers DirtyTree with dirty and records the repositories it was asked about; the other methods come
// from the embedded nil interface.
type dirtyWorktree struct {
	outbound.Worktree
	dirty bool
	asked []string
}

func (w *dirtyWorktree) DirtyTree(_ context.Context, repo string) (bool, error) {
	w.asked = append(w.asked, repo)
	return w.dirty, nil
}

// Without a node the dirty check is the one of this PC, and no remote host is asked.
func TestRouterChecksTheDirtyTreeOfThisPCWhenTheContextHasNoNode(t *testing.T) {
	t.Parallel()
	local := &dirtyWorktree{dirty: true}
	remote := &hostRemotes{}
	router := host.NewWorktreeRouter(local, remote)

	dirty, err := router.DirtyTree(context.Background(), "/repo")

	require.NoError(t, err)
	assert.True(t, dirty)
	assert.Equal(t, []string{"/repo"}, local.asked)
	assert.Empty(t, remote.resolved)
}

// A node in the context answers for its own repository checkout; this PC is not asked.
func TestRouterChecksTheDirtyTreeOfTheNodeInTheContext(t *testing.T) {
	t.Parallel()
	local := &dirtyWorktree{dirty: true}
	node := &dirtyWorktree{dirty: false}
	remote := &hostRemotes{hosts: map[string]outbound.Worktree{"node-ana": node}}
	router := host.NewWorktreeRouter(local, remote)
	ctx := outbound.WithWorktreeNode(context.Background(), "node-ana")

	dirty, err := router.DirtyTree(ctx, "/repo")

	require.NoError(t, err)
	assert.False(t, dirty)
	assert.Equal(t, []string{"node-ana"}, remote.resolved)
	assert.Equal(t, []string{"/repo"}, node.asked)
	assert.Empty(t, local.asked)
}

// A node that cannot be reached fails the check: its state is unknown, so it is not reported clean.
func TestRouterFailsTheDirtyTreeOfAnUnavailableNode(t *testing.T) {
	t.Parallel()
	local := &dirtyWorktree{dirty: true}
	remote := &hostRemotes{err: werrors.ErrNodeNotReady}
	router := host.NewWorktreeRouter(local, remote)
	ctx := outbound.WithWorktreeNode(context.Background(), "node-ana")

	_, err := router.DirtyTree(ctx, "/repo")

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Empty(t, local.asked, "a call for a node never runs on this PC")
}
