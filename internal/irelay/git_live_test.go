package irelay

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

const liveBranch, livePath = "iwf/live-1", "worktrees/demo/live-1"

// liveWorktree creates the task worktree of a node that received the base commit of main, and returns the node, the
// base commit and the worktree folder.
func liveWorktree(t *testing.T) (gitNode, string, string) {
	t.Helper()
	node := startGitNode(t)
	master := newMasterRepo(t)
	base := commitFile(t, master, "app/main.txt", "v1")
	_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)
	_, err = node.create("proj", liveBranch, livePath)
	require.NoError(t, err)
	return node, base, node.worktree(livePath)
}

// rawDiff sends body to the diff route and returns the status and the refusal, for requests the client would not send.
func (n gitNode) rawDiff(t *testing.T, body string) (int, relayproto.ErrorResponse) {
	t.Helper()
	return n.rawPost(t, relayproto.GitWorktreeDiffPath, strconv.Itoa(relayproto.ProtocolVersion), []byte(body))
}

func diffOf(t *testing.T, node gitNode, path string, mode relayproto.DiffMode) relayproto.WorktreeDiffResult {
	t.Helper()
	result, err := relayproto.WorktreeDiff(t.Context(), node.client, node.url, relayproto.WorktreeDiffRequest{Path: path, Mode: mode})
	require.NoError(t, err)
	return result
}

// The base of a worktree is recorded when the node creates it, so the diff does not depend on the master.
func TestGitCreateRecordsTheBaseOfTheTaskBranch(t *testing.T) {
	node, base, _ := liveWorktree(t)
	assert.Equal(t, base, strings.TrimSpace(gitRun(t, node.cache("proj"), "config", "--get", "branch."+liveBranch+".iwfbase")))
}

// The live diff is the commits of the branch, the tracked edits and the new untracked files; the committed diff keeps
// only the commits.
func TestLiveDiffCoversCommitsEditsAndUntrackedFiles(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("v2\n"), 0o600))
	gitRun(t, folder, "commit", "-am", "commit the first change")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("v3\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "new.txt"), []byte("fresh\n"), 0o600))

	live := diffOf(t, node, livePath, relayproto.DiffLive)
	assert.Contains(t, live.Patch, "+v3", "the uncommitted edit is in the live diff")
	assert.Contains(t, live.Patch, "+fresh", "the untracked file is in the live diff")
	assert.Contains(t, live.Patch, "-v1", "the live diff is against the base, so the base content is removed")
	assert.Contains(t, live.Stat, "new.txt")
	require.Len(t, live.Commits, 1)
	assert.Contains(t, live.Commits[0], "commit the first change")
	assert.False(t, live.Truncated)

	committed := diffOf(t, node, livePath, relayproto.DiffCommitted)
	assert.Contains(t, committed.Patch, "+v2")
	assert.NotContains(t, committed.Patch, "+v3", "an uncommitted edit is left out of the committed diff")
	assert.NotContains(t, committed.Patch, "+fresh", "an untracked file is left out of the committed diff")
	assert.Equal(t, live.Commits, committed.Commits)
}

// A worktree with no commits and no changes has an empty diff, not an error.
func TestLiveDiffOfAFreshWorktreeIsEmpty(t *testing.T) {
	node, _, _ := liveWorktree(t)
	result := diffOf(t, node, livePath, relayproto.DiffLive)
	assert.Empty(t, result.Patch)
	assert.Empty(t, result.Stat)
	assert.Empty(t, result.Commits)
}

// A patch over the node limit is cut and flagged, never sent whole.
func TestLiveDiffCutsAPatchOverTheLimit(t *testing.T) {
	node, _, folder := liveWorktree(t)
	big := strings.Repeat("abcdefgh\n", relayproto.MaxDiffPatchBytes/9+1000)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "huge.txt"), []byte(big), 0o600))
	result := diffOf(t, node, livePath, relayproto.DiffLive)
	assert.True(t, result.Truncated)
	assert.LessOrEqual(t, len(result.Patch), relayproto.MaxDiffPatchBytes)
}

// The route answers only for a worktree of this node, inside the roots, and rejects a mode it does not know.
func TestLiveDiffRefusesWhatIsNotATaskWorktree(t *testing.T) {
	node, _, _ := liveWorktree(t)
	require.NoError(t, os.MkdirAll(node.worktree("plain/folder"), 0o750))

	status, body := node.rawDiff(t, `{"path":"../escape","mode":"live"}`)
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, relayproto.CodeInvalidPath, body.Code)

	status, body = node.rawDiff(t, `{"path":"plain/folder","mode":"live"}`)
	assert.Equal(t, http.StatusNotFound, status)
	assert.Equal(t, relayproto.CodeInvalidPath, body.Code)

	status, body = node.rawDiff(t, `{"path":"`+livePath+`","mode":"everything"}`)
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, relayproto.CodeInvalidRequest, body.Code)
}

// A worktree whose base was never recorded is refused, so a diff is never computed against a guessed base.
func TestLiveDiffNeedsTheRecordedBase(t *testing.T) {
	node, _, _ := liveWorktree(t)
	gitRun(t, node.cache("proj"), "config", "--unset", "branch."+liveBranch+".iwfbase")
	status, body := node.rawDiff(t, `{"path":"`+livePath+`","mode":"live"}`)
	assert.Equal(t, http.StatusConflict, status)
	assert.Equal(t, relayproto.CodeBaseNotTransferred, body.Code)
}
