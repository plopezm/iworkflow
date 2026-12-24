package host_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
)

// recordingWorktree is the worktree of this PC in the tests. It records Create and answers WorktreePath; the other
// methods come from the embedded nil interface, so a test that reaches them fails loudly.
type recordingWorktree struct {
	outbound.Worktree
	creates []string
}

func (w *recordingWorktree) WorktreePath(workspaceName string, dirName string) string {
	return "/local/" + workspaceName + "/" + dirName
}

func (w *recordingWorktree) Create(_ context.Context, repo string, _ string, _ string, path string) error {
	w.creates = append(w.creates, repo+"|"+path)
	return nil
}

// hostRemotes resolves the nodes it knows to their worktree, and fails every resolution with err when it is set.
type hostRemotes struct {
	hosts    map[string]outbound.Worktree
	err      error
	resolved []string
}

func (r *hostRemotes) ForNode(nodeID string) (outbound.Worktree, error) {
	r.resolved = append(r.resolved, nodeID)
	if r.err != nil {
		return nil, r.err
	}
	return r.hosts[nodeID], nil
}

// Without a node the router is the worktree of this PC, and never asks a remote host.
func TestRouterUsesThisPCWhenTheContextHasNoNode(t *testing.T) {
	t.Parallel()
	local := &recordingWorktree{}
	remote := &hostRemotes{}
	router := host.NewWorktreeRouter(local, remote)

	require.NoError(t, router.Create(context.Background(), "/repo", "main", "iwf/x", "/wt/x"))

	assert.Equal(t, []string{"/repo|/wt/x"}, local.creates)
	assert.Empty(t, remote.resolved, "a task without node never asks a remote host")
	assert.Equal(t, "/local/ws/dir", router.WorktreePath("ws", "dir"))
}

// A node in the context routes the call to that node's worktree, and this PC is not touched.
func TestRouterRoutesToTheHostOfTheNodeInTheContext(t *testing.T) {
	t.Parallel()
	local := &recordingWorktree{}
	node := &recordingWorktree{}
	remote := &hostRemotes{hosts: map[string]outbound.Worktree{"node-ana": node}}
	router := host.NewWorktreeRouter(local, remote)
	ctx := outbound.WithWorktreeNode(context.Background(), "node-ana")

	require.NoError(t, router.Create(ctx, "/repo", "main", "iwf/x", "/wt/x"))

	assert.Equal(t, []string{"node-ana"}, remote.resolved)
	assert.Equal(t, []string{"/repo|/wt/x"}, node.creates)
	assert.Empty(t, local.creates, "the local worktree is never created for a remote task")
}

// The stub of scope A refuses every node: the call fails with ErrNodeNotReady before any local call.
func TestRouterRefusesAnUnavailableNodeBeforeAnyLocalCall(t *testing.T) {
	t.Parallel()
	local := &recordingWorktree{}
	router := host.NewWorktreeRouter(local, host.NotReadyRemoteWorktrees{})
	ctx := outbound.WithWorktreeNode(context.Background(), "node-ana")

	err := router.Create(ctx, "/repo", "main", "iwf/x", "/wt/x")

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
	assert.Empty(t, local.creates)
}

// Any failure to reach a node surfaces as ErrNodeNotReady, and the cause stays visible.
func TestRouterMapsAHostResolutionFailureToNodeNotReady(t *testing.T) {
	t.Parallel()
	failure := errors.New("unreachable")
	local := &recordingWorktree{}
	router := host.NewWorktreeRouter(local, &hostRemotes{err: failure})
	ctx := outbound.WithWorktreeNode(context.Background(), "node-ana")

	err := router.Create(ctx, "/repo", "main", "iwf/x", "/wt/x")

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
	require.ErrorIs(t, err, failure)
	assert.Empty(t, local.creates)
}

// existsWorktree is a node worktree that answers Exists and records Remove.
type existsWorktree struct {
	recordingWorktree
	exists  bool
	removed []string
}

func (w *existsWorktree) Exists(context.Context, string) (bool, error) { return w.exists, nil }

func (w *existsWorktree) Remove(_ context.Context, repo string, path string, branch string) error {
	w.removed = append(w.removed, repo+"|"+path+"|"+branch)
	return nil
}

// A node that cannot be reached is an error for Exists, never "the folder is gone".
func TestRouterExistsFailsWhenTheNodeCannotBeReached(t *testing.T) {
	t.Parallel()
	failure := errors.New("unreachable")
	router := host.NewWorktreeRouter(&recordingWorktree{}, &hostRemotes{err: failure})
	ctx := outbound.WithWorktreeNode(context.Background(), "node-ana")

	exists, err := router.Exists(ctx, "/wt/x")

	require.ErrorIs(t, err, werrors.ErrNodeNotReady)
	require.ErrorIs(t, err, failure)
	assert.False(t, exists)
}

// Exists asks the host of the node, and Remove runs there too; this PC is not touched.
func TestRouterExistsAndRemoveRunOnTheHostOfTheNode(t *testing.T) {
	t.Parallel()
	node := &existsWorktree{exists: true}
	remote := &hostRemotes{hosts: map[string]outbound.Worktree{"node-ana": node}}
	router := host.NewWorktreeRouter(&recordingWorktree{}, remote)
	ctx := outbound.WithWorktreeNode(context.Background(), "node-ana")

	exists, err := router.Exists(ctx, "/wt/x")
	require.NoError(t, err)
	assert.True(t, exists)
	require.NoError(t, router.Remove(ctx, "/repo", "/wt/x", "iwf/x"))

	assert.Equal(t, []string{"/repo|/wt/x|iwf/x"}, node.removed)
}

// Remove on an unreachable node fails with ErrNodeNotReady and runs nothing.
func TestRouterRemoveFailsWhenTheNodeCannotBeReached(t *testing.T) {
	t.Parallel()
	router := host.NewWorktreeRouter(&recordingWorktree{}, host.NotReadyRemoteWorktrees{})
	ctx := outbound.WithWorktreeNode(context.Background(), "node-ana")

	require.ErrorIs(t, router.Remove(ctx, "/repo", "/wt/x", "iwf/x"), werrors.ErrNodeNotReady)
}

// A remote that resolves a node to no host and no error is refused, not handed on as a nil worktree.
func TestRouterRefusesANilHostWithoutError(t *testing.T) {
	t.Parallel()
	router := host.NewWorktreeRouter(&recordingWorktree{}, &hostRemotes{})
	ctx := outbound.WithWorktreeNode(context.Background(), "node-ana")

	require.ErrorIs(t, router.Create(ctx, "/repo", "main", "iwf/x", "/wt/x"), werrors.ErrNodeNotReady)
}
