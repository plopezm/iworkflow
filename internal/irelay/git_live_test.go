package irelay

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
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
	base, folder := liveWorktreeOn(t, node, "v1")
	return node, base, folder
}

// liveWorktreeLogged is liveWorktree on a node that logs to logs.
func liveWorktreeLogged(t *testing.T, logs *lockedBuffer) (gitNode, string) {
	t.Helper()
	node := startGitNodeLogged(t, DefaultLimits(), slog.New(slog.NewTextHandler(logs, nil)))
	_, folder := liveWorktreeOn(t, node, "v1")
	return node, folder
}

// liveWorktreeOn creates the task worktree on node from a master whose main holds app/main.txt with content, and returns
// the base commit and the worktree folder.
func liveWorktreeOn(t *testing.T, node gitNode, content string) (string, string) {
	t.Helper()
	master := newMasterRepo(t)
	base := commitFile(t, master, "app/main.txt", content)
	_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)
	_, err = node.create("proj", liveBranch, livePath)
	require.NoError(t, err)
	return base, node.worktree(livePath)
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

// shortBlob is the abbreviated object name git prints in an index line for the file at rel in folder.
func shortBlob(t *testing.T, folder string, rel string) string {
	t.Helper()
	return gitRun(t, folder, "hash-object", rel)[:7]
}

// (a) The live diff puts a line break between the tracked output and the output of the new files, so the last tracked
// line never runs into the first header of an untracked file. The patch and the stat are compared exactly.
func TestLiveDiffJoinsTrackedAndUntrackedOutputExactly(t *testing.T) {
	node := startGitNode(t)
	_, folder := liveWorktreeOn(t, node, "v1\n")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("v3\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "new.txt"), []byte("fresh\n"), 0o600))

	result := diffOf(t, node, livePath, relayproto.DiffLive)

	oldBlob := gitRun(t, folder, "rev-parse", "--short=7", "HEAD:app/main.txt")
	wantPatch := "diff --git a/app/main.txt b/app/main.txt\n" +
		"index " + oldBlob + ".." + shortBlob(t, folder, "app/main.txt") + " 100644\n" +
		"--- a/app/main.txt\n" +
		"+++ b/app/main.txt\n" +
		"@@ -1 +1 @@\n" +
		"-v1\n" +
		"+v3\n" +
		"diff --git a/new.txt b/new.txt\n" +
		"new file mode 100644\n" +
		"index 0000000.." + shortBlob(t, folder, "new.txt") + "\n" +
		"--- /dev/null\n" +
		"+++ b/new.txt\n" +
		"@@ -0,0 +1 @@\n" +
		"+fresh\n"
	wantStat := " app/main.txt | 2 +-\n" +
		" 1 file changed, 1 insertion(+), 1 deletion(-)\n" +
		" /dev/null => new.txt | 1 +\n" +
		" 1 file changed, 1 insertion(+)\n"
	assert.Equal(t, wantPatch, result.Patch)
	assert.Equal(t, wantStat, result.Stat)
	assert.False(t, result.Truncated)
}

// (b) A git failure while the new files are listed is an error. A silently shorter diff would hide the files git could
// not list.
func TestUntrackedListingFailureIsAnError(t *testing.T) {
	handler := NewGitHandler(testRoots(t), DefaultLimits(), discardLogger())
	_, err := handler.untracked(t.Context(), t.TempDir(), relayproto.MaxDiffStatBytes, relayproto.MaxDiffPatchBytes)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not a git repository")
}

// (c) A nested repository is a folder entry in git's listing. Its files are not part of this worktree's diff, so the
// folder is listed in the stat as a nested repository, and the diff is not flagged as cut.
func TestLiveDiffListsANestedRepositoryWithoutDiffingIt(t *testing.T) {
	node, _, folder := liveWorktree(t)
	nested := filepath.Join(folder, "vendor", "lib")
	require.NoError(t, os.MkdirAll(nested, 0o750))
	gitRun(t, nested, "init", "-q")
	require.NoError(t, os.WriteFile(filepath.Join(nested, "inside.txt"), []byte("inside\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "new.txt"), []byte("fresh\n"), 0o600))

	result := diffOf(t, node, livePath, relayproto.DiffLive)

	assert.Contains(t, result.Stat, " vendor/lib/ | nested repository\n")
	assert.Contains(t, result.Patch, "+fresh")
	assert.NotContains(t, result.Patch, "inside")
	assert.NotContains(t, result.Patch, "vendor")
	assert.False(t, result.Truncated)
}

// (d) The number of new files one live diff lists is bounded. The files past the bound are left out and the diff says so.
func TestLiveDiffBoundsTheNumberOfNewFiles(t *testing.T) {
	node, _, folder := liveWorktree(t)
	for i := range maxUntrackedFiles + 10 {
		require.NoError(t, os.WriteFile(filepath.Join(folder, fmt.Sprintf("f%03d.txt", i)), []byte("x\n"), 0o600))
	}

	result := diffOf(t, node, livePath, relayproto.DiffLive)

	assert.Equal(t, maxUntrackedFiles, strings.Count(result.Patch, "diff --git "), "only the first files are listed")
	assert.Contains(t, result.Patch, "f000.txt")
	assert.True(t, result.Truncated)
}

// (d) A new file over the per-file bound is left out and the diff says so; the other new files are still shown.
func TestLiveDiffLeavesOutAFileOverTheSizeBound(t *testing.T) {
	node, _, folder := liveWorktree(t)
	huge := strings.Repeat("huge line\n", int(maxUntrackedFileBytes)/10+1)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "huge.txt"), []byte(huge), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "small.txt"), []byte("fresh\n"), 0o600))

	result := diffOf(t, node, livePath, relayproto.DiffLive)

	assert.NotContains(t, result.Patch, "huge line")
	assert.Contains(t, result.Patch, "+fresh")
	assert.True(t, result.Truncated)
}

// (d) The new files share one byte budget with the tracked diff: the diff never grows past the patch cap, and a file is
// either shown whole or left out.
func TestLiveDiffStopsAtThePatchBudgetBetweenWholeFiles(t *testing.T) {
	node, _, folder := liveWorktree(t)
	body := strings.Repeat("filler line\n", (200<<10)/12) + "END\n"
	for i := range 10 {
		require.NoError(t, os.WriteFile(filepath.Join(folder, fmt.Sprintf("big%02d.txt", i)), []byte(body), 0o600))
	}

	result := diffOf(t, node, livePath, relayproto.DiffLive)

	assert.True(t, result.Truncated)
	assert.LessOrEqual(t, len(result.Patch), relayproto.MaxDiffPatchBytes)
	shown := strings.Count(result.Patch, "diff --git ")
	assert.Less(t, shown, 10)
	assert.Equal(t, shown, strings.Count(result.Patch, "\n+END\n"), "every file shown is whole")
}

// (d) A new file git cannot read is left out with the reason git gave in the node log. It does not fail the diff.
func TestLiveDiffLeavesOutAnUnreadableFileAndLogsWhy(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
	logs := &lockedBuffer{}
	node, folder := liveWorktreeLogged(t, logs)
	locked := filepath.Join(folder, "locked.txt")
	require.NoError(t, os.WriteFile(locked, []byte("private\n"), 0o600))
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o600) })
	require.NoError(t, os.WriteFile(filepath.Join(folder, "open.txt"), []byte("fresh\n"), 0o600))

	result := diffOf(t, node, livePath, relayproto.DiffLive)

	assert.Contains(t, result.Patch, "+fresh")
	assert.NotContains(t, result.Patch, "private")
	assert.True(t, result.Truncated)
	assert.Contains(t, logs.String(), "locked.txt", "the node log names the file")
	assert.Contains(t, logs.String(), "Permission denied", "the node log keeps the reason git gave")
}

// (d) A symbolic link among the new files is not followed: its target may lie outside the worktree.
func TestLiveDiffDoesNotFollowASymlinkOutsideTheWorktree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating a symbolic link needs a privilege Windows tests do not have")
	}
	logs := &lockedBuffer{}
	node, folder := liveWorktreeLogged(t, logs)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	require.NoError(t, os.WriteFile(outside, []byte("outside-secret\n"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(folder, "link.txt")))

	result := diffOf(t, node, livePath, relayproto.DiffLive)

	assert.NotContains(t, result.Patch, "outside-secret")
	assert.NotContains(t, result.Stat, "link.txt")
	assert.True(t, result.Truncated)
	assert.Contains(t, logs.String(), "link.txt")
}
