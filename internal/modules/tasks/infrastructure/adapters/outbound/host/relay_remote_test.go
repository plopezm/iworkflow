package host_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
)

// endpointsByID answers the lookups it holds; any other node is unknown. A failure is returned for every lookup when
// lookupErr is set.
type endpointsByID struct {
	nodes     map[string]outbound.NodeEndpoint
	lookupErr error
}

func (e *endpointsByID) Lookup(_ context.Context, id string) (outbound.NodeEndpoint, bool, error) {
	if e.lookupErr != nil {
		return outbound.NodeEndpoint{}, false, e.lookupErr
	}
	node, ok := e.nodes[id]
	return node, ok, nil
}

// unreachableEndpoint is an enabled node that nothing listens on: the dial fails at once.
func unreachableEndpoint() outbound.NodeEndpoint {
	return outbound.NodeEndpoint{ID: "node-ana", Address: "127.0.0.1:1", Fingerprint: "00", Enabled: true}
}

func newMasterIdentity(t *testing.T) relayproto.Identity {
	t.Helper()
	identity, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	return identity
}

// A node the master cannot use is refused with ErrNodeNotReady: unknown, disabled, or a failed lookup. The cause of a
// failed lookup stays in the chain.
func TestRelayRemoteRefusesNodesItCannotUse(t *testing.T) {
	t.Parallel()
	lookupFailure := errors.New("registry unreadable")
	cases := map[string]struct {
		endpoints outbound.NodeEndpoints
		nodeID    string
		cause     error
	}{
		"unknown node": {endpoints: &endpointsByID{}, nodeID: "node-nobody"},
		"disabled node": {
			endpoints: &endpointsByID{nodes: map[string]outbound.NodeEndpoint{
				"node-ana": {ID: "node-ana", Address: "10.0.0.5:7443", Fingerprint: "ab", Enabled: false},
			}},
			nodeID: "node-ana",
		},
		"lookup failure": {endpoints: &endpointsByID{lookupErr: lookupFailure}, nodeID: "node-ana", cause: lookupFailure},
		"no node at all": {endpoints: &endpointsByID{}, nodeID: ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			remote := host.NewRelayRemote(tc.endpoints, newMasterIdentity(t), t.TempDir())

			_, err := remote.ForNode(tc.nodeID)

			require.Error(t, err)
			assert.True(t, errors.Is(err, werrors.ErrNodeNotReady), "got %v", err)
			if tc.cause != nil {
				assert.True(t, errors.Is(err, tc.cause), "the cause must stay in the chain: %v", err)
			}
		})
	}
}

// Operations that no node call serves yet are refused with ErrNodeNotReady, without dialing the node. The list is the
// contract of this adapter: a method moves out of it only with its own node call and test.
func TestRelayRemoteRefusesTheOperationsThatHaveNoNodeCall(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	remote := host.NewRelayRemote(&endpointsByID{nodes: map[string]outbound.NodeEndpoint{
		"node-ana": unreachableEndpoint(),
	}}, newMasterIdentity(t), t.TempDir())
	worktree, err := remote.ForNode("node-ana")
	require.NoError(t, err)

	calls := map[string]func() error{
		"ListBranches":    func() error { _, e := worktree.ListBranches(ctx, "/repo"); return e },
		"RefreshRemotes":  func() error { return worktree.RefreshRemotes(ctx, "/repo") },
		"BranchExists":    func() error { _, e := worktree.BranchExists(ctx, "/repo", "main"); return e },
		"CommitAll":       func() error { _, e := worktree.CommitAll(ctx, "/wt", "wip"); return e },
		"Diff":            func() error { _, e := worktree.Diff(ctx, "/repo", "main", "iwf/x"); return e },
		"DiffFingerprint": func() error { _, e := worktree.DiffFingerprint(ctx, "/repo", "main", "iwf/x"); return e },
		"PinRange":        func() error { _, e := worktree.PinRange(ctx, "/repo", "main", "iwf/x", "pin"); return e },
		"DiffRange":       func() error { _, e := worktree.DiffRange(ctx, "/repo", models.DiffRange{}); return e },
		"Merge":           func() error { _, e := worktree.Merge(ctx, "/repo", "main", "iwf/x", "msg"); return e },
		"DirtyTree":       func() error { _, e := worktree.DirtyTree(ctx, "/repo"); return e },
		"RemoveContainer": func() error { return worktree.RemoveContainer(ctx, "/wt/container") },
	}
	for name, call := range calls {
		err := call()
		assert.True(t, errors.Is(err, werrors.ErrNodeNotReady), "%s: got %v", name, err)
	}
}

// The live diffs are node calls: an unreachable node is not ready, and a worktree outside the worktrees folder never
// reaches the wire.
func TestRelayRemoteLiveDiffOnAnUnreachableNodeIsNotReady(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := t.TempDir()
	remote := host.NewRelayRemote(&endpointsByID{nodes: map[string]outbound.NodeEndpoint{
		"node-ana": unreachableEndpoint(),
	}}, newMasterIdentity(t), root)
	worktree, err := remote.ForNode("node-ana")
	require.NoError(t, err)
	path := filepath.Join(root, "ws", "wt")

	_, err = worktree.DiffLive(ctx, path, "main")
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
	_, err = worktree.DiffCommitted(ctx, path, "main")
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
}

// The event stream of a node that cannot be reached is not ready, as every other node call is.
func TestRelayRemoteEventsOnAnUnreachableNodeIsNotReady(t *testing.T) {
	t.Parallel()
	remote := host.NewRelayRemote(&endpointsByID{nodes: map[string]outbound.NodeEndpoint{
		"node-ana": unreachableEndpoint(),
	}}, newMasterIdentity(t), t.TempDir())

	_, err := remote.Events(context.Background(), "node-ana")
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady)
}

// Exists keeps no memory of created worktrees: a fresh master asks the node by path, and an unreachable node is
// ErrNodeNotReady instead of "the folder is gone".
func TestRelayRemoteExistsOnAnUnreachableNodeIsNotReady(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	remote := host.NewRelayRemote(&endpointsByID{nodes: map[string]outbound.NodeEndpoint{
		"node-ana": unreachableEndpoint(),
	}}, newMasterIdentity(t), root)
	worktree, err := remote.ForNode("node-ana")
	require.NoError(t, err)

	exists, err := worktree.Exists(context.Background(), filepath.Join(root, "ws", "task"))

	require.Error(t, err)
	assert.False(t, exists)
	assert.True(t, errors.Is(err, werrors.ErrNodeNotReady))
}

// Create without a transferred base is refused before any dial: the start flow must transfer the base first.
func TestRelayRemoteCreateWithoutATransferredBaseIsRefused(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	remote := host.NewRelayRemote(&endpointsByID{nodes: map[string]outbound.NodeEndpoint{
		"node-ana": unreachableEndpoint(),
	}}, newMasterIdentity(t), root)
	worktree, err := remote.ForNode("node-ana")
	require.NoError(t, err)

	err = worktree.Create(context.Background(), "/repo", "main", "iwf/x", filepath.Join(root, "ws", "x"))

	assert.True(t, errors.Is(err, outbound.ErrNodeBaseNotTransferred), "got %v", err)
}

// A worktree path outside the worktrees folder never reaches the wire.
func TestRelayRemoteRefusesAWorktreeOutsideTheWorktreesFolder(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	remote := host.NewRelayRemote(&endpointsByID{nodes: map[string]outbound.NodeEndpoint{
		"node-ana": unreachableEndpoint(),
	}}, newMasterIdentity(t), root)
	worktree, err := remote.ForNode("node-ana")
	require.NoError(t, err)
	ctx := outbound.WithNodeBase(context.Background(), "refs/iwf-relay-bundle/abc")

	err = worktree.Create(ctx, "/repo", "main", "iwf/x", filepath.Join(filepath.Dir(root), "elsewhere"))

	require.Error(t, err)
	assert.False(t, errors.Is(err, werrors.ErrNodeNotReady), "a bad path is a caller error, not a node outage")
}
