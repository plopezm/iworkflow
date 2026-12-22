package tasks_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
)

// resultFixture is a task worktree created on a node from a base of the master repository, with the master side of it.
type resultFixture struct {
	remote     *host.RelayRemote
	endpoint   outbound.NodeEndpoint
	worktree   outbound.Worktree
	ctx        context.Context
	repo       string
	base       string
	worktrees  string
	path       string
	nodeFolder string
}

const resultBranch string = "iwf/task-1"

// startResultFixture runs a node, sends it the base of a fresh repository and creates the task worktree on the node.
func startResultFixture(t *testing.T) resultFixture {
	t.Helper()
	isolateGit(t)
	master, worktrees := newMaster(t)
	endpoint, nodeRoot := startRelayNode(t, master, true)
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, localWorktreeFor(t, worktrees))
	repo := newGitRepository(t)
	repoKey := outbound.NodeRepoKey(repo)
	base := gitCmd(t, repo, "rev-parse", "main")

	ref := bundleTransfer(t, remote, repo, repoKey, "main")
	worktree, err := remote.ForNode(endpoint.ID)
	require.NoError(t, err)
	path := filepath.Join(worktrees, "ws", "task-1")
	ctx := outbound.WithNodeBase(context.Background(), ref)
	require.NoError(t, worktree.Create(ctx, repo, "main", resultBranch, path))

	return resultFixture{
		remote: remote, endpoint: endpoint, worktree: worktree, ctx: context.Background(), repo: repo, base: base,
		worktrees: worktrees, path: path, nodeFolder: filepath.Join(nodeRoot, "ws", "task-1"),
	}
}

// editOnNode writes a file in the node worktree, as the agent does while the task runs.
func (f resultFixture) editOnNode(t *testing.T, name string, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(f.nodeFolder, name), []byte(content), 0o600))
}

// The node commits the pending work of its worktree with one call, and a second call commits nothing.
func TestResultSyncCommitsThePendingWorkOfTheNodeWorktree(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")

	committed, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip")
	require.NoError(t, err)
	assert.True(t, committed)
	assert.Equal(t, "pi: wip", gitCmd(t, f.nodeFolder, "log", "-1", "--format=%s"))

	committed, err = f.worktree.CommitAll(f.ctx, f.path, "pi: again")
	require.NoError(t, err)
	assert.False(t, committed, "nothing is pending the second time")
}

// The master fetches the node's branch into refs/relay/<node>/<task> of its own repository, and the tip it stores is
// the head the node reports.
func TestResultSyncFetchesTheNodeHeadIntoTheMasterRepository(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	_, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip")
	require.NoError(t, err)
	head := gitCmd(t, f.nodeFolder, "rev-parse", "HEAD")
	ref, err := outbound.NodeResultRef(f.endpoint.ID, "task-1")
	require.NoError(t, err)

	fetched, err := f.remote.FetchBranch(f.ctx, f.endpoint.ID, f.repo, f.path, resultBranch, ref)
	require.NoError(t, err)
	assert.Equal(t, head, fetched)
	assert.Equal(t, head, gitCmd(t, f.repo, "rev-parse", ref), "the master holds the node's commit under the result ref")
}

// The node removes the worktree only while its branch is at the head the master confirmed. A head it does not match is
// refused with the node's own code, and the worktree and its commits are kept.
func TestResultSyncRemovesTheNodeWorktreeOnlyAtTheConfirmedHead(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	_, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip")
	require.NoError(t, err)
	head := gitCmd(t, f.nodeFolder, "rev-parse", "HEAD")

	err = f.worktree.Remove(outbound.WithConfirmedHead(f.ctx, f.base), f.repo, f.path, resultBranch)
	var refused *relayproto.RemoteError
	require.True(t, errors.As(err, &refused), "a node that refuses the head answers with its own error: %v", err)
	assert.Equal(t, relayproto.CodeHeadNotConfirmed, refused.Code)
	assert.DirExists(t, f.nodeFolder, "the worktree is kept")
	assert.Equal(t, head, gitCmd(t, f.nodeFolder, "rev-parse", "HEAD"), "the commits are kept")

	require.NoError(t, f.worktree.Remove(outbound.WithConfirmedHead(f.ctx, head), f.repo, f.path, resultBranch))
	assert.NoDirExists(t, f.nodeFolder, "the confirmed worktree is removed on the node")
}

// A node that holds uncommitted work of the task refuses the removal with worktree_dirty. The master takes that as a removal
// not done yet, not as a removed copy: the error is retryable (not ready), the node keeps the work, and the removal goes
// through once the work is committed and its new head is confirmed.
func TestResultSyncKeepsAWorktreeWithUncommittedWorkUntilItIsCommitted(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	_, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip")
	require.NoError(t, err)
	head := gitCmd(t, f.nodeFolder, "rev-parse", "HEAD")
	f.editOnNode(t, "late.txt", "edited after the commit\n")

	err = f.worktree.Remove(outbound.WithConfirmedHead(f.ctx, head), f.repo, f.path, resultBranch)
	require.Error(t, err)
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "the removal is retried later; it is not reported as an error of the node")
	var refused *relayproto.RemoteError
	require.True(t, errors.As(err, &refused), "the node's own refusal stays in the chain: %v", err)
	assert.Equal(t, relayproto.ErrorCode("worktree_dirty"), refused.Code)
	assert.DirExists(t, f.nodeFolder, "the node keeps the worktree")
	assert.FileExists(t, filepath.Join(f.nodeFolder, "late.txt"), "the late edit is kept")

	committed, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip again")
	require.NoError(t, err)
	assert.True(t, committed)
	newHead := gitCmd(t, f.nodeFolder, "rev-parse", "HEAD")
	require.NoError(t, f.worktree.Remove(outbound.WithConfirmedHead(f.ctx, newHead), f.repo, f.path, resultBranch))
	assert.NoDirExists(t, f.nodeFolder, "the committed worktree is removed once its new head is confirmed")
}

// The container folder of a multi-project task is the master's: it is removed on this PC, as a local task's is, and a
// missing one is not an error.
func TestResultSyncRemovesTheMasterContainerFolder(t *testing.T) {
	f := startResultFixture(t)
	container := filepath.Join(f.worktrees, "ws", "multi")
	require.NoError(t, os.MkdirAll(filepath.Join(container, "repo"), 0o750))

	require.NoError(t, f.worktree.RemoveContainer(f.ctx, container))
	assert.NoDirExists(t, container)
	require.NoError(t, f.worktree.RemoveContainer(f.ctx, container), "a missing container is not an error")
}

// A node that cannot be reached is not ready for either call, and the master repository gets no result ref: the sync
// stays pending on the master and the node keeps the work.
func TestResultSyncOnAnUnreachableNodeIsNotReadyAndWritesNothing(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	repo := newGitRepository(t)
	endpoint := outbound.NodeEndpoint{ID: "node-ana", Address: "127.0.0.1:1", Fingerprint: "00", Enabled: true}
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, localWorktreeFor(t, worktrees))
	worktree, err := remote.ForNode(endpoint.ID)
	require.NoError(t, err)
	path := filepath.Join(worktrees, "ws", "task-1")
	ref, err := outbound.NodeResultRef(endpoint.ID, "task-1")
	require.NoError(t, err)

	_, err = worktree.CommitAll(context.Background(), path, "pi: wip")
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "a commit on an unreachable node is not ready")
	_, err = remote.FetchBranch(context.Background(), endpoint.ID, repo, path, resultBranch, ref)
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "a fetch from an unreachable node is not ready")
	assert.False(t, strings.Contains(gitCmd(t, repo, "for-each-ref", "refs/relay"), ref), "no result ref is written")
}

// The master keeps a node's copy under refs/relay/<node>/<task>, and an identifier that cannot be a ref component never
// names one. The confirmed head travels in the context, and nothing else carries it.
func TestResultSyncRefsAndConfirmedHeadAreSafeAndExplicit(t *testing.T) {
	ref, err := outbound.NodeResultRef("node-ana", "0f3c-task")
	require.NoError(t, err)
	assert.Equal(t, "refs/relay/node-ana/0f3c-task", ref)
	for _, unsafe := range []string{"", "../x", "a b", "a/b", "-lead", "x.lock"} {
		_, err := outbound.NodeResultRef(unsafe, "task-1")
		assert.ErrorIs(t, err, outbound.ErrUnsafeResultRef, "node %q", unsafe)
		_, err = outbound.NodeResultRef("node-ana", unsafe)
		assert.ErrorIs(t, err, outbound.ErrUnsafeResultRef, "task %q", unsafe)
	}
	assert.Empty(t, outbound.ConfirmedHeadOf(context.Background()), "nothing is confirmed by default")
	assert.Equal(t, "abc", outbound.ConfirmedHeadOf(outbound.WithConfirmedHead(context.Background(), "abc")))
}
