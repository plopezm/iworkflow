package tasks_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/outbound/host"
)

// syncedResultFixture is a task whose node branch was committed on the node and fetched into the master repository under
// its result ref. It returns the fixture, the result ref and the head the node committed.
func syncedResultFixture(t *testing.T) (resultFixture, string, string) {
	t.Helper()
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	_, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip")
	require.NoError(t, err)
	head := gitCmd(t, f.nodeFolder, "rev-parse", "HEAD")
	ref, err := outbound.NodeResultRef(f.endpoint.ID, "task-1")
	require.NoError(t, err)
	fetched, err := f.remote.FetchBranch(f.ctx, f.endpoint.ID, f.repo, f.path, resultBranch, ref)
	require.NoError(t, err)
	require.Equal(t, head, fetched)
	return f, ref, head
}

// The diff of a synced result is the diff the local adapter gives for the same commit: same stat, patch and commits.
func TestSyncedResultDiffIsTheLocalDiffOfTheSameCommit(t *testing.T) {
	f, ref, head := syncedResultFixture(t)
	gitCmd(t, f.repo, "branch", "compare", head)

	want, err := localWorktreeFor(t, f.worktrees).Diff(f.ctx, f.repo, "main", "compare")
	require.NoError(t, err)
	got, err := f.worktree.Diff(f.ctx, f.repo, "main", ref)

	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Contains(t, got.Stat, "edit.txt")
	assert.Contains(t, got.Patch, "+work")
	require.Len(t, got.Commits, 1)
	assert.Contains(t, got.Commits[0], "pi: wip")
}

// The fingerprint of a synced result equals the local fingerprint of the same commit.
func TestSyncedResultDiffFingerprintIsTheLocalOne(t *testing.T) {
	f, ref, head := syncedResultFixture(t)
	gitCmd(t, f.repo, "branch", "compare", head)

	want, err := localWorktreeFor(t, f.worktrees).DiffFingerprint(f.ctx, f.repo, "main", "compare")
	require.NoError(t, err)
	got, err := f.worktree.DiffFingerprint(f.ctx, f.repo, "main", ref)

	require.NoError(t, err)
	assert.Equal(t, want, got)
}

// Pinning a synced result fixes the same range the local adapter fixes, and the pin ref keeps the head after the result
// ref goes away.
func TestSyncedResultPinRangeIsTheLocalRangeAndKeepsTheHead(t *testing.T) {
	f, ref, head := syncedResultFixture(t)
	gitCmd(t, f.repo, "branch", "compare", head)

	want, err := localWorktreeFor(t, f.worktrees).PinRange(f.ctx, f.repo, "main", "compare", "refs/iworkflow/tasks/local-1")
	require.NoError(t, err)
	got, err := f.worktree.PinRange(f.ctx, f.repo, "main", ref, "refs/iworkflow/tasks/relay-1")

	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Equal(t, head, gitCmd(t, f.repo, "rev-parse", "refs/iworkflow/tasks/relay-1"))
}

// A fixed range of a synced result is diffed the same way the local adapter diffs it.
func TestSyncedResultDiffRangeIsTheLocalDiffOfTheRange(t *testing.T) {
	f, _, head := syncedResultFixture(t)
	rng := models.DiffRange{BaseSHA: f.base, HeadSHA: head}

	want, err := localWorktreeFor(t, f.worktrees).DiffRange(f.ctx, f.repo, rng)
	require.NoError(t, err)
	got, err := f.worktree.DiffRange(f.ctx, f.repo, rng)

	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Contains(t, got.Patch, "+work")
}

// Merging a synced result integrates it into the base of the master repository like a local task branch: the base gets a
// merge commit whose second parent is the node head, and the file is there.
func TestSyncedResultMergeIntegratesTheResultIntoTheBase(t *testing.T) {
	f, ref, head := syncedResultFixture(t)

	outcome, err := f.worktree.Merge(f.ctx, f.repo, "main", ref, "Merge tarea pi: task-1")

	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	assert.Equal(t, head, gitCmd(t, f.repo, "rev-parse", "main^2"), "the node head is the second parent of the merge")
	assert.Equal(t, "work", gitCmd(t, f.repo, "show", "main:edit.txt"))
}

// A conflict between the result and the base leaves the base as it was and keeps the result ref, so the task can be
// resolved or discarded later.
func TestSyncedResultMergeConflictLeavesTheBaseAndTheResultRef(t *testing.T) {
	f, ref, head := syncedResultFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.repo, "edit.txt"), []byte("other\n"), 0o600))
	gitCmd(t, f.repo, "add", "edit.txt")
	gitCmd(t, f.repo, "commit", "-q", "-m", "master edit")
	before := gitCmd(t, f.repo, "rev-parse", "main")

	outcome, err := f.worktree.Merge(f.ctx, f.repo, "main", ref, "Merge tarea pi: task-1")

	require.NoError(t, err)
	assert.True(t, outcome.Conflict)
	assert.Contains(t, outcome.Files, "edit.txt")
	assert.Equal(t, before, gitCmd(t, f.repo, "rev-parse", "main"), "the base is untouched")
	assert.Equal(t, head, gitCmd(t, f.repo, "rev-parse", ref), "the result ref is kept")
}

// Before the master holds the copy, every operation on the result fails closed as not ready: nothing is diffed, pinned or
// merged, and the base and the pin refs stay as they were. A branch name that is not a result ref is refused the same way.
func TestResultOperationsFailClosedBeforeTheSyncIsFetched(t *testing.T) {
	f := startResultFixture(t)
	f.editOnNode(t, "edit.txt", "work\n")
	_, err := f.worktree.CommitAll(f.ctx, f.path, "pi: wip")
	require.NoError(t, err)
	head := gitCmd(t, f.nodeFolder, "rev-parse", "HEAD")
	ref, err := outbound.NodeResultRef(f.endpoint.ID, "task-1")
	require.NoError(t, err)
	before := gitCmd(t, f.repo, "rev-parse", "main")

	_, err = f.worktree.Diff(f.ctx, f.repo, "main", ref)
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "diff")
	_, err = f.worktree.DiffFingerprint(f.ctx, f.repo, "main", ref)
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "fingerprint")
	_, err = f.worktree.PinRange(f.ctx, f.repo, "main", ref, "refs/iworkflow/tasks/early")
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "pin")
	_, err = f.worktree.DiffRange(f.ctx, f.repo, models.DiffRange{BaseSHA: f.base, HeadSHA: head})
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "range of a commit the master does not hold")
	assert.ErrorIs(t, err, werrors.NodeResultNotSynced(), "a range the master does not hold is the typed not-synced refusal, so the page translates it")
	_, err = f.worktree.Merge(f.ctx, f.repo, "main", ref, "Merge tarea pi: task-1")
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "merge")
	_, err = f.worktree.Diff(f.ctx, f.repo, "main", resultBranch)
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "a branch name that is not a result ref")

	assert.Equal(t, before, gitCmd(t, f.repo, "rev-parse", "main"), "the base is untouched")
	assert.Empty(t, gitCmd(t, f.repo, "for-each-ref", "refs/iworkflow"), "no pin ref is written")
}

// The master releases the copy of a result with one call: the ref is gone, the work stays on the base, and a second call
// is not an error. A ref outside the result namespace is never deleted.
func TestReleaseResultDeletesTheMasterCopyAndKeepsTheMergedWork(t *testing.T) {
	f, ref, _ := syncedResultFixture(t)
	_, err := f.worktree.Merge(f.ctx, f.repo, "main", ref, "Merge tarea pi: task-1")
	require.NoError(t, err)

	require.NoError(t, f.remote.ReleaseResult(f.ctx, f.repo, ref))

	assert.Empty(t, gitCmd(t, f.repo, "for-each-ref", "refs/relay"), "no result ref leaks after the merge")
	assert.Equal(t, "work", gitCmd(t, f.repo, "show", "main:edit.txt"), "the merged work stays on the base")
	require.NoError(t, f.remote.ReleaseResult(f.ctx, f.repo, ref), "a copy already released is not an error")
	assert.Error(t, f.remote.ReleaseResult(f.ctx, f.repo, "refs/heads/main"), "a ref outside the result namespace is refused")
	assert.Equal(t, "work", gitCmd(t, f.repo, "show", "main:edit.txt"))
}

// A local task is answered by this PC exactly as before: the router sends a call without a node to the local adapter, on
// the local branch, and a local merge creates no result ref.
func TestLocalTaskDiffAndMergeThroughTheRouterAreUnchanged(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	endpoint, _ := startRelayNode(t, master, true)
	local := localWorktreeFor(t, worktrees)
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, local)
	router := host.NewWorktreeRouter(local, remote)
	repo := newGitRepository(t)
	gitCmd(t, repo, "checkout", "-q", "-b", "iwf/local-1")
	require.NoError(t, os.WriteFile(filepath.Join(repo, "local.txt"), []byte("local\n"), 0o600))
	gitCmd(t, repo, "add", "local.txt")
	gitCmd(t, repo, "commit", "-q", "-m", "pi: local")
	gitCmd(t, repo, "checkout", "-q", "main")

	diff, err := router.Diff(context.Background(), repo, "main", "iwf/local-1")
	require.NoError(t, err)
	assert.Contains(t, diff.Stat, "local.txt")
	require.Len(t, diff.Commits, 1)
	assert.True(t, strings.Contains(diff.Commits[0], "pi: local"))

	outcome, err := router.Merge(context.Background(), repo, "main", "iwf/local-1", "Merge tarea pi: local")
	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	assert.Equal(t, "local", gitCmd(t, repo, "show", "main:local.txt"))
	assert.Empty(t, gitCmd(t, repo, "for-each-ref", "refs/relay"), "a local merge keeps no result ref")
}

// The dirty check of a remote task reads the master repository, which the master owns: it answers from this PC, and the
// node is not asked for it.
func TestDirtyTreeOfARemoteTaskReadsTheMasterRepository(t *testing.T) {
	f := startResultFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.repo, "README.md"), []byte("cambiado\n"), 0o600))

	dirty, err := f.worktree.DirtyTree(f.ctx, f.repo)

	require.NoError(t, err)
	assert.True(t, dirty, "a tracked change in the master repository is dirty")
}

// The master lists the result refs it holds, and a released copy is gone from that listing: the stale sweep reads them here.
func TestListResultsReportsTheMasterCopiesUntilTheyAreReleased(t *testing.T) {
	f, ref, _ := syncedResultFixture(t)

	refs, err := f.remote.ListResults(f.ctx, f.repo)
	require.NoError(t, err)
	assert.Equal(t, []string{ref}, refs)

	require.NoError(t, f.remote.ReleaseResult(f.ctx, f.repo, ref))
	refs, err = f.remote.ListResults(f.ctx, f.repo)
	require.NoError(t, err)
	assert.Empty(t, refs, "a released copy is not listed any more")
}

// A node that is disabled after its result was synced does not block the master copy: the diff, the range pin and the merge
// of that result run on the master through the router, with no node in the call. The node itself stays fail-closed: a call
// that needs it is refused as not ready.
func TestSyncedResultOperationsWorkWhileItsNodeIsDisabled(t *testing.T) {
	isolateGit(t)
	master, worktrees := newMaster(t)
	endpoint, nodeRoot := startRelayNode(t, master, true)
	remote := host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: endpoint}}, master, worktrees, localWorktreeFor(t, worktrees))
	repo := newGitRepository(t)
	ref := bundleTransfer(t, remote, repo, outbound.NodeRepoKey(repo), "main")
	worktree, err := remote.ForNode(endpoint.ID)
	require.NoError(t, err)
	path := filepath.Join(worktrees, "ws", "task-1")
	require.NoError(t, worktree.Create(outbound.WithNodeBase(context.Background(), ref), repo, "main", resultBranch, path))
	require.NoError(t, os.WriteFile(filepath.Join(nodeRoot, "ws", "task-1", "edit.txt"), []byte("work\n"), 0o600))
	_, err = worktree.CommitAll(context.Background(), path, "pi: wip")
	require.NoError(t, err)
	syncedRef, err := outbound.NodeResultRef(endpoint.ID, "task-1")
	require.NoError(t, err)
	_, err = remote.FetchBranch(context.Background(), endpoint.ID, repo, path, resultBranch, syncedRef)
	require.NoError(t, err)

	disabled := endpoint
	disabled.Enabled = false
	local := localWorktreeFor(t, worktrees)
	withoutNode := host.NewWorktreeRouter(local, host.NewRelayRemote(nodeEndpoints{nodes: map[string]outbound.NodeEndpoint{endpoint.ID: disabled}}, master, worktrees, local))

	_, err = withoutNode.Diff(context.Background(), repo, "main", syncedRef)
	require.NoError(t, err, "the diff of the master copy does not ask the node")
	_, err = withoutNode.PinRange(context.Background(), repo, "main", syncedRef, "refs/iworkflow/tasks/disabled")
	require.NoError(t, err, "the range of the master copy is pinned without the node")
	outcome, err := withoutNode.Merge(context.Background(), repo, "main", syncedRef, "Merge tarea pi: task-1")
	require.NoError(t, err)
	assert.False(t, outcome.Conflict)
	assert.Equal(t, "work", gitCmd(t, repo, "show", "main:edit.txt"))

	err = withoutNode.Create(outbound.WithWorktreeNode(context.Background(), endpoint.ID), repo, "main", "iwf/task-2", filepath.Join(worktrees, "ws", "task-2"))
	assert.ErrorIs(t, err, werrors.ErrNodeNotReady, "a call that needs the node stays fail-closed")
}
