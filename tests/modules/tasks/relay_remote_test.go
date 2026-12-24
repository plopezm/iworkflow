package tasks_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/irelay"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/git"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
)

// nodeEndpoints answers the lookups of the test nodes; any other identifier is unknown.
type nodeEndpoints struct {
	nodes map[string]outbound.NodeEndpoint
}

func (e nodeEndpoints) Lookup(_ context.Context, id string) (outbound.NodeEndpoint, bool, error) {
	node, ok := e.nodes[id]
	return node, ok, nil
}

// startRelayNode runs an irelay node the way cmd/irelay does: a node identity, its roots and the limits, served on a
// loopback listener that accepts only the master identity. It returns the endpoint the master dials and the node root.
// The node stops when the test ends.
func startRelayNode(t *testing.T, master relayproto.Identity, enabled bool) (outbound.NodeEndpoint, string) {
	t.Helper()
	endpoint, root, _ := startRelayNodeWithHub(t, master, enabled)
	return endpoint, root
}

// startRelayNodeWithHub is startRelayNode that also returns the event hub the node serves, so a test can watch the
// events the node publishes.
func startRelayNodeWithHub(t *testing.T, master relayproto.Identity, enabled bool) (outbound.NodeEndpoint, string, *irelay.EventHub) {
	t.Helper()
	return startRelayNodeWithBins(t, master, enabled, map[string]string{"claude": agentProgram(t)})
}

// agentProgram is an executable that stands for Claude Code on the node: the node runs it from the override it is given.
func agentProgram(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o700))
	return path
}

// startRelayNodeWithBins is startRelayNodeWithHub with the agent programs the node is given (irelay --agent-bin): a
// program missing from bins is one the node does not have.
func startRelayNodeWithBins(t *testing.T, master relayproto.Identity, enabled bool, bins map[string]string) (outbound.NodeEndpoint, string, *irelay.EventHub) {
	t.Helper()
	node, err := relayproto.NewIdentity("ana", time.Now())
	require.NoError(t, err)
	root := realDir(t, t.TempDir())
	roots, err := irelay.NewRoots([]string{root})
	require.NoError(t, err)
	ln, err := irelay.Listen(context.Background(), "127.0.0.1:0")
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := irelay.NewEventHub(logger)
	go func() {
		done <- irelay.ServeListener(ctx, ln, node, master.Fingerprint, roots, irelay.DefaultLimits(), hub, logger, irelay.WithAgentBins(bins))
	}()
	t.Cleanup(func() {
		cancel()
		assert.NoError(t, <-done)
	})
	return outbound.NodeEndpoint{
		ID: "node-ana", Name: "Ana", Address: ln.Addr().String(), Fingerprint: node.Fingerprint, Enabled: enabled,
	}, root, hub
}

// newMaster returns the master identity and the worktrees folder of the master.
func newMaster(t *testing.T) (relayproto.Identity, string) {
	t.Helper()
	master, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	return master, realDir(t, t.TempDir())
}

// bundleTransfer packs the base of repo the way the start flow does and sends it to the node. It returns the ref the
// node stored, which the start flow passes to Create.
func bundleTransfer(t *testing.T, remote outbound.NodeTransfer, repo string, repoKey string, base string) string {
	t.Helper()
	adapter, err := git.NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)
	bundle, err := adapter.BundleBase(context.Background(), repo, base, nil, t.TempDir())
	require.NoError(t, err)
	ref, err := remote.TransferBase(context.Background(), "node-ana", repoKey, bundle.Path, bundle.Tip)
	require.NoError(t, err)
	return ref
}

// The worktree of a task is created on the node from the transferred base, its folder uses forward slashes on the wire,
// and it can be found, checked and removed through the master.
func TestRelayRemoteCreatesChecksAndRemovesTheWorktreeOnTheNode(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	endpoint, nodeRoot := startRelayNode(t, master, true)
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, localWorktreeFor(t, worktrees))
	repo := newGitRepository(t)
	repoKey := outbound.NodeRepoKey(repo)

	ref := bundleTransfer(t, remote, repo, repoKey, "main")
	worktree, err := remote.ForNode(endpoint.ID)
	require.NoError(t, err)
	path := filepath.Join(worktrees, "ws", "task-1")
	ctx := outbound.WithNodeBase(context.Background(), ref)

	require.NoError(t, worktree.Create(ctx, repo, "main", "iwf/task-1", path))

	cache := filepath.Join(nodeRoot, "relay-cache", repoKey+".git")
	assert.Equal(t, "iwf/task-1", gitCmd(t, cache, "rev-parse", "--abbrev-ref", "iwf/task-1"))
	require.FileExists(t, filepath.Join(nodeRoot, "ws", "task-1", ".git"), "the worktree lives at the same relative path")
	exists, err := worktree.Exists(context.Background(), path)
	require.NoError(t, err)
	assert.True(t, exists)

	require.NoError(t, worktree.Remove(context.Background(), repo, path, "iwf/task-1"))

	exists, err = worktree.Exists(context.Background(), path)
	require.NoError(t, err)
	assert.False(t, exists)
	assert.NoDirExists(t, filepath.Join(nodeRoot, "ws", "task-1"))
}

// A node that is disabled, or whose pinned fingerprint is not the one the node presents, is not ready. The cause stays in
// the chain: a fingerprint mismatch is reported as such.
func TestRelayRemoteFailsWithNodeNotReadyForDisabledAndUntrustedNodes(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	endpoint, _ := startRelayNode(t, master, true)
	repo := newGitRepository(t)
	repoKey := outbound.NodeRepoKey(repo)

	untrusted := endpoint
	untrusted.Fingerprint = strings.Repeat("0", 64)
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: untrusted}}, master, worktrees, localWorktreeFor(t, worktrees))
	adapter, err := git.NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)
	bundle, err := adapter.BundleBase(context.Background(), repo, "main", nil, t.TempDir())
	require.NoError(t, err)
	_, err = remote.TransferBase(context.Background(), endpoint.ID, repoKey, bundle.Path, bundle.Tip)
	require.Error(t, err)
	assert.True(t, errors.Is(err, werrors.ErrNodeNotReady), "got %v", err)
	assert.True(t, errors.Is(err, relayproto.ErrFingerprintMismatch), "the pin mismatch must stay in the chain: %v", err)

	revoked := endpoint
	revoked.Enabled = false
	remote = host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{revoked.ID: revoked}}, master, worktrees, localWorktreeFor(t, worktrees))
	_, err = remote.ForNode(revoked.ID)
	assert.True(t, errors.Is(err, werrors.ErrNodeNotReady))
}

// A node that cannot be reached is not ready: its answers would be a guess, so Exists fails instead of saying "gone".
func TestRelayRemoteUnreachableNodeIsNotReady(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := closed.Addr().String()
	require.NoError(t, closed.Close())
	endpoint := outbound.NodeEndpoint{ID: "node-ana", Address: address, Fingerprint: strings.Repeat("a", 64), Enabled: true}
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, localWorktreeFor(t, worktrees))
	repo := newGitRepository(t)
	adapter, err := git.NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)
	bundle, err := adapter.BundleBase(context.Background(), repo, "main", nil, t.TempDir())
	require.NoError(t, err)

	_, err = remote.TransferBase(context.Background(), endpoint.ID, outbound.NodeRepoKey(repo), bundle.Path, bundle.Tip)

	require.Error(t, err)
	assert.True(t, errors.Is(err, werrors.ErrNodeNotReady))
}

// The router sends the calls of a task with a node to that node, and the calls without one stay on this PC.
func TestRouterRunsNodeTasksOnTheNodeAndLocalTasksOnThisPC(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	endpoint, nodeRoot := startRelayNode(t, master, true)
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, localWorktreeFor(t, worktrees))
	local, err := git.NewWorktreeAdapter(worktrees)
	require.NoError(t, err)
	router := host.NewWorktreeRouter(local, remote)
	repo := newGitRepository(t)
	repoKey := outbound.NodeRepoKey(repo)
	path := filepath.Join(worktrees, "ws", "task-2")

	ref := bundleTransfer(t, remote, repo, repoKey, "main")
	nodeCtx := outbound.WithWorktreeNode(outbound.WithNodeBase(context.Background(), ref), endpoint.ID)
	require.NoError(t, router.Create(nodeCtx, repo, "main", "iwf/task-2", path))

	require.FileExists(t, filepath.Join(nodeRoot, "ws", "task-2", ".git"))
	onNode, err := router.Exists(nodeCtx, path)
	require.NoError(t, err)
	assert.True(t, onNode)
	onThisPC, err := router.Exists(context.Background(), path)
	require.NoError(t, err)
	assert.False(t, onThisPC, "the worktree was created on the node, not on this PC")
	assert.NoDirExists(t, path)
}

// The node sees the repository under a key that is a valid node repo key, stable for one folder and distinct for
// two folders that share a name.
func TestNodeRepoKeyIsValidStableAndDistinct(t *testing.T) {
	pattern := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	first := outbound.NodeRepoKey("/home/ana/src/api")
	second := outbound.NodeRepoKey("/home/ana/src/api")
	other := outbound.NodeRepoKey("/home/bob/api")

	assert.Equal(t, first, second)
	assert.NotEqual(t, first, other)
	assert.Regexp(t, pattern, first)
	assert.Regexp(t, pattern, outbound.NodeRepoKey("/weird name/..é"))
	assert.False(t, strings.Contains(outbound.NodeRepoKey("/a/b"), ".."))
}

// localWorktreeFor is this PC's worktree host over root, decorated the way the composition root decorates it. The remote
// host answers the synced results of the node tasks through it, so the tests use the same stack.
func localWorktreeFor(t *testing.T, root string) outbound.Worktree {
	t.Helper()
	adapter, err := git.NewWorktreeAdapter(root)
	require.NoError(t, err)
	return git.NewCachingWorktree(adapter)
}

// The file tree of a task worktree on a node is read through the node: the root and a folder list with forward-slash
// paths, a path that leaves the worktree is refused by the node, and the node's folder is never read from this PC.
func TestRelayRemoteListsTheTreeOfANodeWorktree(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	endpoint, nodeRoot := startRelayNode(t, master, true)
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, localWorktreeFor(t, worktrees))
	repo := newGitRepository(t)
	repoKey := outbound.NodeRepoKey(repo)
	ref := bundleTransfer(t, remote, repo, repoKey, "main")
	worktree, err := remote.ForNode(endpoint.ID)
	require.NoError(t, err)
	path := filepath.Join(worktrees, "ws", "task-1")
	require.NoError(t, worktree.Create(outbound.WithNodeBase(context.Background(), ref), repo, "main", "iwf/task-1", path))

	folder := filepath.Join(nodeRoot, "ws", "task-1")
	require.NoError(t, os.MkdirAll(filepath.Join(folder, "src", "pkg"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "src", "pkg", "lib.go"), []byte("package pkg\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "README.md"), []byte("hola\n"), 0o600))

	root, err := remote.ListTree(context.Background(), endpoint.ID, path, "")
	require.NoError(t, err)
	assert.Contains(t, root, models.NodeTreeEntry{Name: "src", Path: "src", Directory: true})
	assert.Contains(t, root, models.NodeTreeEntry{Name: "README.md", Path: "README.md"})
	for _, entry := range root {
		assert.NotEqual(t, ".git", entry.Name, "the git metadata is never listed")
	}

	nested, err := remote.ListTree(context.Background(), endpoint.ID, path, "src/pkg")
	require.NoError(t, err)
	assert.Equal(t, []models.NodeTreeEntry{{Name: "lib.go", Path: "src/pkg/lib.go"}}, nested)

	_, err = remote.ListTree(context.Background(), endpoint.ID, path, "../..")
	require.Error(t, err)
	var refused *relayproto.RemoteError
	require.ErrorAs(t, err, &refused, "the node refuses a path that leaves the worktree")
	assert.Equal(t, relayproto.CodeInvalidPath, refused.Code)
}
