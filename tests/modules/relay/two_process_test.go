// Package relay_test is the two-process integration test of relay mode: the real irelay binary runs as a node process,
// and the master runs in this test process, on the same wire the iworkflow server uses (S12, S13). Every repository is a
// temporary git repository; the user's home and iworkflow home are never touched (isolateGit).
package relay_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/relayproto"
	relayapp "iworkflow/internal/modules/relay_nodes/application"
	relaymodels "iworkflow/internal/modules/relay_nodes/domain/models"
	relayapi "iworkflow/internal/modules/relay_nodes/infrastructure/adapters/outbound/api"
	relaypersistence "iworkflow/internal/modules/relay_nodes/infrastructure/adapters/outbound/persistence"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/git"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
)

// nodeID is the identifier the master knows the test node by.
const nodeID string = "node-ana"

// taskBranch and taskWorktree name the task the tests run on the node: the branch and the folder under the node root.
const (
	taskBranch   string = "iwf/task-1"
	taskWorktree string = "ws/task-1"
	taskID       string = "task-1"
)

// fixedEndpoints answers the node lookups of the master: the node the test started, by its identifier.
type fixedEndpoints struct {
	mu    sync.Mutex
	nodes map[string]outbound.NodeEndpoint
}

func (e *fixedEndpoints) Lookup(_ context.Context, id string) (outbound.NodeEndpoint, bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	node, ok := e.nodes[id]
	return node, ok, nil
}

// master is the iworkflow side of a test: its identity, its worktrees folder, and the remote host over the nodes.
type master struct {
	identity  relayproto.Identity
	worktrees string
	endpoints *fixedEndpoints
	remote    *host.RelayRemote
}

// newMaster builds the master the way the composition root does: the remote host dials the nodes it is given with the
// master identity, and answers the local worktree calls through this PC's git adapter.
func newMaster(t *testing.T) *master {
	t.Helper()
	identity, err := relayproto.NewIdentity("master", time.Now())
	require.NoError(t, err)
	worktrees := realDir(t, t.TempDir())
	endpoints := &fixedEndpoints{nodes: map[string]outbound.NodeEndpoint{}}
	adapter, err := git.NewWorktreeAdapter(worktrees)
	require.NoError(t, err)
	local := git.NewCachingWorktree(adapter)
	return &master{
		identity:  identity,
		worktrees: worktrees,
		endpoints: endpoints,
		remote:    host.NewRelayRemote(endpoints, identity, worktrees, local),
	}
}

// registerEndpoint registers the node as the master's lookup endpoint (the record the remote host resolves a node id to),
// with the fingerprint the node printed. It is the test's stand-in for adding the node in the settings: it does not probe
// or verify the node, so a wrong fingerprint is only refused later, by the handshake.
func (m *master) registerEndpoint(node *nodeProcess) outbound.NodeEndpoint {
	return m.registerNode(nodeID, "ana", node)
}

// registerNode registers a node under id and name, so a test with two nodes registers each one the way registerEndpoint does.
func (m *master) registerNode(id string, name string, node *nodeProcess) outbound.NodeEndpoint {
	endpoint := outbound.NodeEndpoint{ID: id, Name: name, Address: node.Address, Fingerprint: node.Fingerprint, Enabled: true}
	m.endpoints.mu.Lock()
	defer m.endpoints.mu.Unlock()
	m.endpoints.nodes[id] = endpoint
	return endpoint
}

// nodeFolderOf is the folder of the test task on the node, under the node's allowed root.
func nodeFolderOf(root string) string {
	return filepath.Join(root, filepath.FromSlash(taskWorktree))
}

// startTestNode runs one irelay process over root, with the data folder and the master of the test.
func startTestNode(t *testing.T, bin string, m *master, dataDir string, root string, listen string) *nodeProcess {
	t.Helper()
	return startNode(t, bin, nodeOptions{
		Listen:            listen,
		DataDir:           dataDir,
		Root:              root,
		MasterFingerprint: m.identity.Fingerprint,
		Home:              realDir(t, t.TempDir()),
	})
}

// transferBase packs the base of repo the way the start flow does and sends it to the node. It returns the ref the node
// stored the base under, which Create needs.
func transferBase(t *testing.T, m *master, repo string) string {
	t.Helper()
	ctx := contextWithin(t, time.Minute)
	adapter, err := git.NewWorktreeAdapter(t.TempDir())
	require.NoError(t, err)
	bundle, err := adapter.BundleBase(ctx, repo, "main", nil, t.TempDir())
	require.NoError(t, err)
	ref, err := m.remote.TransferBase(ctx, nodeID, outbound.NodeRepoKey(repo), bundle.Path, bundle.Tip)
	require.NoError(t, err)
	return ref
}

// createTaskWorktree creates the test task's worktree on the node from the transferred base.
func createTaskWorktree(t *testing.T, m *master, repo string, ref string) (outbound.Worktree, string) {
	t.Helper()
	ctx := contextWithin(t, time.Minute)
	worktree, err := m.remote.ForNode(nodeID)
	require.NoError(t, err)
	path := filepath.Join(m.worktrees, filepath.FromSlash(taskWorktree))
	require.NoError(t, worktree.Create(outbound.WithNodeBase(ctx, ref), repo, "main", taskBranch, path))
	return worktree, path
}

// TestTwoProcessPairingPinsTheNodeAndRefusesUnknownPeers walks the settings side (S2, S13): the node is added with the
// fingerprint it printed and probes online; a wrong fingerprint is untrusted; an unpinned master and a version mismatch
// are refused at the handshake; a killed node probes offline.
func TestTwoProcessPairingPinsTheNodeAndRefusesUnknownPeers(t *testing.T) {
	bin := requireIrelay(t)
	isolateGit(t)
	m := newMaster(t)
	root := realDir(t, t.TempDir())
	node := startTestNode(t, bin, m, realDir(t, t.TempDir()), root, "127.0.0.1:0")
	ctx := contextWithin(t, 30*time.Second)

	repo := relaypersistence.NewNodeRepository(dbtest.New(t))
	added, err := relayapp.NewAddNode(repo, fixedID{}, fixedClock{at: time.Now()}).Execute(ctx, relayapp.AddNodeInput{
		Name: "ana", Address: node.Address, Fingerprint: node.Fingerprint,
	})
	require.NoError(t, err)
	probe := relayapi.NewProbe(m.identity)
	check := relayapp.NewCheckNodes(repo, probe, 10*time.Second)

	statuses, err := check.Execute(ctx)
	require.NoError(t, err)
	require.Len(t, statuses, 1)
	assert.Equal(t, added.ID(), statuses[0].NodeID)
	assert.Equal(t, relaymodels.StateOnline, statuses[0].State, "a pinned node with the master's identity probes online")

	wrong, err := relaymodels.NewNode("node-wrong", "ana-wrong", node.Address, strings.Repeat("0", 64), true, time.Now())
	require.NoError(t, err)
	untrusted := probe.Probe(ctx, wrong)
	assert.Equal(t, relaymodels.StateUntrusted, untrusted.State, "a fingerprint the node does not present is untrusted")

	intruder, err := relayproto.NewIdentity("intruder", time.Now())
	require.NoError(t, err)
	_, err = relayproto.Handshake(ctx, relayproto.NewClient(intruder, node.Fingerprint), "https://"+node.Address)
	require.Error(t, err, "a master whose certificate the node did not pin is refused")

	_, err = relayproto.HandshakeVersion(ctx, relayproto.NewClient(m.identity, node.Fingerprint), "https://"+node.Address, relayproto.ProtocolVersion-1)
	var mismatch *relayproto.VersionMismatchError
	require.ErrorAs(t, err, &mismatch, "an outdated master is refused with both versions named")
	assert.Equal(t, relayproto.ProtocolVersion, mismatch.Remote)
	assert.ErrorContains(t, err, "version mismatch")

	node.stop()
	offline, err := check.Execute(ctx)
	require.NoError(t, err)
	require.Len(t, offline, 1)
	assert.Equal(t, relaymodels.StateOffline, offline[0].State, "a killed node probes offline")
}

// TestTwoProcessWorktreeDiffTerminalAndResultSync walks the task on the node: the base is transferred and the worktree
// is created from it, the live diff sees the node's edits, a terminal runs a shell command on the node, and the finished
// work is copied under refs/relay/<node>/<task> before the node removes its worktree (S5, S8, S9, S10).
func TestTwoProcessWorktreeDiffTerminalAndResultSync(t *testing.T) {
	bin := requireIrelay(t)
	isolateGit(t)
	m := newMaster(t)
	root := realDir(t, t.TempDir())
	node := startTestNode(t, bin, m, realDir(t, t.TempDir()), root, "127.0.0.1:0")
	m.registerEndpoint(node)
	repo := newGitRepo(t)
	ctx := contextWithin(t, 60*time.Second)

	ref := transferBase(t, m, repo)
	worktree, path := createTaskWorktree(t, m, repo, ref)
	folder := nodeFolderOf(root)
	require.FileExists(t, filepath.Join(folder, ".git"), "the worktree was created on the node, under its root")
	assert.NoDirExists(t, path, "nothing was created on this PC")

	require.NoError(t, os.WriteFile(filepath.Join(folder, "live.txt"), []byte("edit on the node\n"), 0o600))
	live, err := worktree.DiffLive(ctx, path, "main")
	require.NoError(t, err)
	assert.Contains(t, live.Stat+live.Patch, "live.txt", "the live diff sees the uncommitted file on the node")

	client := relayproto.NewClient(m.identity, node.Fingerprint)
	terminal, err := relayproto.OpenTerminal(ctx, client, "https://"+node.Address, relayproto.TerminalOpen{
		Path: taskWorktree, Name: "sh", Args: []string{"-c", "echo relay-$((6*7)); cat live.txt"}, Rows: 24, Cols: 80,
	})
	require.NoError(t, err)
	out := readAllWithin(t, terminal, 30*time.Second)
	assert.Contains(t, string(out), "relay-42", "the program ran on the node")
	assert.Contains(t, string(out), "edit on the node", "the program ran inside the task worktree")
	code, exited := terminal.ExitCode()
	require.True(t, exited)
	assert.Equal(t, 0, code)
	require.NoError(t, terminal.Close())

	committed, err := worktree.CommitAll(ctx, path, "pi: task-1")
	require.NoError(t, err)
	assert.True(t, committed, "the node commits the work it left uncommitted (S10)")

	resultRef, err := outbound.NodeResultRef(nodeID, taskID)
	require.NoError(t, err)
	held, err := m.remote.HasResult(ctx, repo, resultRef)
	require.NoError(t, err)
	assert.False(t, held, "the master holds no copy before the fetch")

	_, err = m.remote.FetchBranch(ctx, nodeID, repo, path, taskBranch, resultRef)
	require.NoError(t, err)
	held, err = m.remote.HasResult(ctx, repo, resultRef)
	require.NoError(t, err)
	assert.True(t, held, "the master holds the copy after the fetch")
	assert.Equal(t, "pi: task-1", gitCmd(t, repo, "log", "-1", "--format=%s", resultRef))
	assert.Equal(t, "edit on the node", gitCmd(t, repo, "show", resultRef+":live.txt"))

	require.NoError(t, worktree.Remove(ctx, repo, path, taskBranch), "the node removes its worktree once the copy is confirmed")
	assert.NoDirExists(t, folder)
}

// TestTwoProcessPendingSyncRetriesAfterTheNodeComesBack walks the outage (S10): the node dies with the task's work on
// its disk, the fetch fails as not ready so the result stays pending, and once the node is back on the same address
// and identity the same fetch completes and the node removes its worktree.
func TestTwoProcessPendingSyncRetriesAfterTheNodeComesBack(t *testing.T) {
	bin := requireIrelay(t)
	isolateGit(t)
	m := newMaster(t)
	root := realDir(t, t.TempDir())
	dataDir := realDir(t, t.TempDir())
	listen := freeAddress(t)
	node := startTestNode(t, bin, m, dataDir, root, listen)
	m.registerEndpoint(node)
	repo := newGitRepo(t)
	ctx := contextWithin(t, 60*time.Second)

	ref := transferBase(t, m, repo)
	worktree, path := createTaskWorktree(t, m, repo, ref)
	require.NoError(t, os.WriteFile(filepath.Join(nodeFolderOf(root), "work.txt"), []byte("pending work\n"), 0o600))
	_, err := worktree.CommitAll(ctx, path, "pi: task-1")
	require.NoError(t, err)
	fingerprint := node.Fingerprint
	resultRef, err := outbound.NodeResultRef(nodeID, taskID)
	require.NoError(t, err)

	node.stop()
	_, err = m.remote.FetchBranch(ctx, nodeID, repo, path, taskBranch, resultRef)
	require.Error(t, err, "a dead node cannot copy the result")
	assert.True(t, errors.Is(err, werrors.ErrNodeNotReady), "the failure is the typed not-ready one, so the caller keeps the result pending: %v", err)
	held, err := m.remote.HasResult(ctx, repo, resultRef)
	require.NoError(t, err)
	assert.False(t, held, "nothing was copied while the node was down")
	assert.FileExists(t, filepath.Join(nodeFolderOf(root), "work.txt"), "the node keeps its worktree while the copy is pending")

	// The restart keeps the identity the master pinned (asserted below), so the endpoint registered before the stop still
	// holds. It is registered again from the restarted process; the values are the same, so this only makes the retry use the
	// restarted node's endpoint explicitly.
	back := startTestNode(t, bin, m, dataDir, root, listen)
	require.Equal(t, fingerprint, back.Fingerprint, "a restart keeps the identity the master pinned")
	m.registerEndpoint(back)

	_, err = m.remote.FetchBranch(ctx, nodeID, repo, path, taskBranch, resultRef)
	require.NoError(t, err, "the retry completes once the node answers")
	held, err = m.remote.HasResult(ctx, repo, resultRef)
	require.NoError(t, err)
	assert.True(t, held)
	assert.Equal(t, "pending work", gitCmd(t, repo, "show", resultRef+":work.txt"))
	require.NoError(t, worktree.Remove(ctx, repo, path, taskBranch))
	assert.NoDirExists(t, nodeFolderOf(root))
}

// fixedID hands the registry the identifier of the test node.
type fixedID struct{}

func (fixedID) NewID() string { return nodeID }

// fixedClock is the clock of the node registry in the test.
type fixedClock struct{ at time.Time }

func (c fixedClock) Now() time.Time { return c.at }
