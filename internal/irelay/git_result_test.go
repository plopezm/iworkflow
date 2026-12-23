package irelay

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// resultWorktree is a task worktree the node created from a transferred base, with the base commit it branched from.
func resultWorktree(t *testing.T) (gitNode, string, string, string) {
	t.Helper()
	node, base, folder := liveWorktree(t)
	return node, base, folder, node.worktree(livePath)
}

// downloadBranch asks the node for the bundle of the branch at path and returns the bytes and the head the node named.
func downloadBranch(t *testing.T, node gitNode, path string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	result, err := relayproto.DownloadBranch(t.Context(), node.client, node.url, relayproto.BranchBundleRequest{Path: path}, &buf)
	require.NoError(t, err)
	return buf.Bytes(), result.Head
}

// The commit route makes one commit of every pending change of the task branch, and says so: a second call with nothing
// pending commits nothing and moves no branch.
func TestCommitWorktreeCommitsPendingChangesOnceAndReportsNothingLeft(t *testing.T) {
	node, _, folder, _ := resultWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("v2\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "new.txt"), []byte("fresh\n"), 0o600))

	first, err := relayproto.CommitWorktree(t.Context(), node.client, node.url, relayproto.CommitWorktreeRequest{Path: livePath, Message: "pi: wip"})
	require.NoError(t, err)
	assert.True(t, first.Committed, "the pending edit and the new file are committed")
	assert.Equal(t, "pi: wip", gitRun(t, folder, "log", "-1", "--format=%s"))
	assert.Equal(t, "", gitRun(t, folder, "status", "--porcelain"), "nothing is left uncommitted")
	head := gitRun(t, folder, "rev-parse", "HEAD")

	second, err := relayproto.CommitWorktree(t.Context(), node.client, node.url, relayproto.CommitWorktreeRequest{Path: livePath, Message: "pi: again"})
	require.NoError(t, err)
	assert.False(t, second.Committed, "a clean worktree commits nothing")
	assert.Equal(t, head, gitRun(t, folder, "rev-parse", "HEAD"), "the branch does not move")
}

// The commit route serves only task worktrees of the node and needs a message.
func TestCommitWorktreeRefusesWhatIsNotATaskWorktreeAndAnEmptyMessage(t *testing.T) {
	node, _, _, _ := resultWorktree(t)
	require.NoError(t, os.MkdirAll(node.worktree("plain/folder"), 0o750))

	_, err := relayproto.CommitWorktree(t.Context(), node.client, node.url, relayproto.CommitWorktreeRequest{Path: "plain/folder", Message: "pi: wip"})
	requireRefusal(t, err, 404, relayproto.CodeInvalidPath)

	_, err = relayproto.CommitWorktree(t.Context(), node.client, node.url, relayproto.CommitWorktreeRequest{Path: livePath, Message: ""})
	requireRefusal(t, err, 400, relayproto.CodeInvalidRequest)
}

// The branch bundle carries the task commits on top of the recorded base, and names the head it delivers. A master that
// fetches it gets exactly that head.
func TestBranchBundleCarriesTheTaskCommitsOnTopOfTheBaseAndItsHead(t *testing.T) {
	// The base is made in the same master repository the bundle is fetched into: the prerequisite must exist there.
	node := startGitNode(t)
	master := newMasterRepo(t)
	base := commitFile(t, master, "app/main.txt", "v1")
	_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)
	_, err = node.create("proj", liveBranch, livePath)
	require.NoError(t, err)
	folder := node.worktree(livePath)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("v2\n"), 0o600))
	_, err = relayproto.CommitWorktree(t.Context(), node.client, node.url, relayproto.CommitWorktreeRequest{Path: livePath, Message: "pi: wip"})
	require.NoError(t, err)
	head := gitRun(t, folder, "rev-parse", "HEAD")

	data, announced := downloadBranch(t, node, livePath)
	assert.Equal(t, head, announced, "the node names the head the bundle delivers")
	assert.Equal(t, []string{base}, bundlePrerequisites(data), "only the commits after the base travel")

	bundle := filepath.Join(realDir(t), "result.bundle")
	require.NoError(t, os.WriteFile(bundle, data, 0o600))
	gitRun(t, master, "fetch", bundle, "+refs/heads/"+liveBranch+":refs/relay/test/task")
	assert.Equal(t, head, gitRun(t, master, "rev-parse", "refs/relay/test/task"), "the fetched tip is the node head")
}

// A worktree without commits of its own still downloads: the bundle is the whole branch and names the base as head.
func TestBranchBundleOfAWorktreeWithoutCommitsNamesTheBase(t *testing.T) {
	node, base, _, _ := resultWorktree(t)
	data, announced := downloadBranch(t, node, livePath)
	assert.Equal(t, base, announced)
	assert.NotEmpty(t, data)
}

// Removal with a confirmed head removes the worktree and the branch only when the branch still is at that commit.
func TestRemoveWithConfirmedHeadRemovesTheBranchOnlyAtTheConfirmedCommit(t *testing.T) {
	node, _, folder, _ := resultWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("v2\n"), 0o600))
	_, err := relayproto.CommitWorktree(t.Context(), node.client, node.url, relayproto.CommitWorktreeRequest{Path: livePath, Message: "pi: wip"})
	require.NoError(t, err)
	_, confirmed := downloadBranch(t, node, livePath)

	require.NoError(t, relayproto.RemoveWorktree(t.Context(), node.client, node.url, relayproto.RemoveWorktreeRequest{
		Repo: "proj", Path: livePath, Branch: liveBranch, ConfirmedHead: confirmed,
	}))
	assert.False(t, isDir(folder), "the worktree folder is gone")
	assert.False(t, gitOK(node.cache("proj"), "rev-parse", "--verify", "--quiet", "refs/heads/"+liveBranch), "the task branch is gone")
}

// A head the master did not confirm refuses the removal, and nothing is removed: the node keeps the work.
func TestRemoveRefusesAHeadThatWasNotConfirmedAndKeepsTheWork(t *testing.T) {
	node, base, folder, _ := resultWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("v2\n"), 0o600))
	_, err := relayproto.CommitWorktree(t.Context(), node.client, node.url, relayproto.CommitWorktreeRequest{Path: livePath, Message: "pi: wip"})
	require.NoError(t, err)
	head := gitRun(t, folder, "rev-parse", "HEAD")
	require.NotEqual(t, base, head)

	err = relayproto.RemoveWorktree(t.Context(), node.client, node.url, relayproto.RemoveWorktreeRequest{
		Repo: "proj", Path: livePath, Branch: liveBranch, ConfirmedHead: base,
	})
	requireRefusal(t, err, 409, relayproto.CodeHeadNotConfirmed)
	assert.True(t, isDir(folder), "the worktree is kept")
	assert.Equal(t, head, gitRun(t, folder, "rev-parse", "HEAD"), "the commits are kept")
}

// A confirmed head that is not a commit id is refused before git runs.
func TestRemoveRefusesAConfirmedHeadThatIsNotACommitID(t *testing.T) {
	node, _, folder, _ := resultWorktree(t)
	err := relayproto.RemoveWorktree(t.Context(), node.client, node.url, relayproto.RemoveWorktreeRequest{
		Repo: "proj", Path: livePath, Branch: liveBranch, ConfirmedHead: strings.Repeat("z", 40),
	})
	requireRefusal(t, err, 400, relayproto.CodeInvalidRequest)
	assert.True(t, isDir(folder))
}
