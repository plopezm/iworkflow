package irelay

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// requireAPIRefusal checks that err is a refusal of the node's own with status and code, as the handler answers it.
func requireAPIRefusal(t *testing.T, err error, status int, code relayproto.ErrorCode) {
	t.Helper()
	var refusal *apiError
	require.True(t, errors.As(err, &refusal), "want a refusal, got %v", err)
	assert.Equal(t, status, refusal.status)
	assert.Equal(t, code, refusal.code)
}

// commitOf makes one commit of the pending work of the worktree at livePath, with the message given.
func commitOf(t *testing.T, node gitNode, message string) {
	t.Helper()
	_, err := relayproto.CommitWorktree(t.Context(), node.client, node.url, relayproto.CommitWorktreeRequest{Path: livePath, Message: message})
	require.NoError(t, err)
}

// A confirmed head does not make a worktree with uncommitted work removable: an edit made after the commit, and a new
// file, are each refused with worktree_dirty, and nothing is removed. Once the work is committed and its new head
// confirmed, the same removal goes through.
func TestRemoveRefusesADirtyWorktreeAndKeepsEveryEdit(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		content string
	}{
		{name: "a tracked file edited after the commit", path: "app/main.txt", content: "v3 after the commit\n"},
		{name: "an untracked file added after the commit", path: "new.txt", content: "fresh\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node, _, folder, _ := resultWorktree(t)
			require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("v2\n"), 0o600))
			commitOf(t, node, "pi: wip")
			head := gitRun(t, folder, "rev-parse", "HEAD")
			require.NoError(t, os.WriteFile(filepath.Join(folder, filepath.FromSlash(tt.path)), []byte(tt.content), 0o600))

			err := relayproto.RemoveWorktree(t.Context(), node.client, node.url, relayproto.RemoveWorktreeRequest{
				Repo: "proj", Path: livePath, Branch: liveBranch, ConfirmedHead: head,
			})
			requireRefusal(t, err, 409, relayproto.ErrorCode("worktree_dirty"))
			assert.DirExists(t, folder, "the worktree is kept")
			assert.True(t, gitOK(node.cache("proj"), "rev-parse", "--verify", "--quiet", "refs/heads/"+liveBranch), "the task branch is kept")
			assert.Equal(t, head, gitRun(t, folder, "rev-parse", "HEAD"), "the commits are kept")
			kept, readErr := os.ReadFile(filepath.Join(folder, filepath.FromSlash(tt.path)))
			require.NoError(t, readErr)
			assert.Equal(t, tt.content, string(kept), "the edit is kept byte for byte")

			commitOf(t, node, "pi: wip again")
			newHead := gitRun(t, folder, "rev-parse", "HEAD")
			require.NoError(t, relayproto.RemoveWorktree(t.Context(), node.client, node.url, relayproto.RemoveWorktreeRequest{
				Repo: "proj", Path: livePath, Branch: liveBranch, ConfirmedHead: newHead,
			}))
			assert.NoDirExists(t, folder, "the committed worktree is removed once its new head is confirmed")
		})
	}
}

// A staged check that fails with an exit code other than 0 (no changes) or 1 (changes) is an error of the commit: the node
// does not take it for pending changes and go on to commit. A branch ref that names a blob makes git diff --cached exit
// with 129, and the node logs the step that failed.
func TestCommitWorktreeRefusesAStagedCheckThatFailsInsteadOfCommitting(t *testing.T) {
	logs := &lockedBuffer{}
	node, folder := liveWorktreeLogged(t, logs)
	blob := gitRun(t, folder, "hash-object", "-w", "app/main.txt")
	require.NoError(t, os.WriteFile(filepath.Join(node.cache("proj"), "refs", "heads", filepath.FromSlash(liveBranch)), []byte(blob+"\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "new.txt"), []byte("fresh\n"), 0o600))

	_, err := relayproto.CommitWorktree(t.Context(), node.client, node.url, relayproto.CommitWorktreeRequest{Path: livePath, Message: "pi: wip"})
	requireRefusal(t, err, 500, relayproto.CodeInternal)
	assert.Contains(t, logs.String(), "diff --cached --quiet", "the failed check is the step that failed")
	assert.NotContains(t, logs.String(), "commit -q -m", "no commit is attempted after a check that did not answer")
}

// The commit message is limited to MaxCommitMessageBytes: a message at the limit is committed, one byte over is refused,
// and the pending work stays uncommitted.
func TestCommitWorktreeAcceptsAMessageAtTheLimitAndRefusesOneOverIt(t *testing.T) {
	node, _, folder, _ := resultWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "new.txt"), []byte("fresh\n"), 0o600))

	over := strings.Repeat("m", relayproto.MaxCommitMessageBytes+1)
	_, err := relayproto.CommitWorktree(t.Context(), node.client, node.url, relayproto.CommitWorktreeRequest{Path: livePath, Message: over})
	requireRefusal(t, err, 400, relayproto.CodeInvalidRequest)
	assert.Equal(t, "?? new.txt", gitRun(t, folder, "status", "--porcelain"), "the refused message commits nothing")

	atLimit := strings.Repeat("m", relayproto.MaxCommitMessageBytes)
	result, err := relayproto.CommitWorktree(t.Context(), node.client, node.url, relayproto.CommitWorktreeRequest{Path: livePath, Message: atLimit})
	require.NoError(t, err)
	assert.True(t, result.Committed)
	assert.Equal(t, atLimit, gitRun(t, folder, "log", "-1", "--format=%B"))
}

// A branch that moves while its bundle is written is refused with head_moved: the bundle and the head it names would not
// match, so the master asks again. The branch is moved by a failpoint that runs right after the bundle is written.
func TestBranchBundleRefusesABranchThatMovesWhileItIsWritten(t *testing.T) {
	node, _, folder, _ := resultWorktree(t)
	roots, err := NewRoots([]string{node.root})
	require.NoError(t, err)
	h := NewGitHandler(roots, DefaultLimits(), discardLogger())
	h.failpoint = func(step string) error {
		if step == "bundle written" {
			gitRun(t, folder, "commit", "--allow-empty", "-m", "moved on")
		}
		return nil
	}

	_, _, err = h.exportBranch(t.Context(), folder, liveBranch)
	requireAPIRefusal(t, err, 409, relayproto.CodeHeadMoved)
}

// A branch the node no longer has is refused with branch_not_found, and no bundle bytes are sent.
func TestBranchBundleRefusesABranchThatIsGone(t *testing.T) {
	node, _, _, _ := resultWorktree(t)
	gitRun(t, node.cache("proj"), "update-ref", "-d", branchRef(liveBranch))

	var buf bytes.Buffer
	_, err := relayproto.DownloadBranch(t.Context(), node.client, node.url, relayproto.BranchBundleRequest{Path: livePath}, &buf)
	requireRefusal(t, err, 404, relayproto.CodeBranchNotFound)
	assert.Zero(t, buf.Len())
}

// A folder that is another git repository is not a worktree of the node: its own dirty state is not read, and the removal
// is refused as it always was, with nothing deleted.
func TestRemoveOfAnotherRepositoryIsRefusedAndNotReadAsAWorktree(t *testing.T) {
	node, _, _, _ := resultWorktree(t)
	other := node.worktree("worktrees/demo/other")
	require.NoError(t, os.MkdirAll(other, 0o750))
	gitRun(t, other, "init", "-q")
	require.NoError(t, os.WriteFile(filepath.Join(other, "wip.txt"), []byte("mine"), 0o600))

	err := relayproto.RemoveWorktree(t.Context(), node.client, node.url, relayproto.RemoveWorktreeRequest{
		Repo: "proj", Path: "worktrees/demo/other", Branch: liveBranch,
	})
	requireRefusal(t, err, http.StatusConflict, relayproto.CodeWorktreeRemoveRefused)
	assert.FileExists(t, filepath.Join(other, "wip.txt"), "the other repository is not touched")
}

// A removal that is repeated after the first one finished has nothing left to confirm: with the worktree and its branch
// already gone, a confirmed head still lets the removal go through.
func TestRemoveWithAConfirmedHeadProceedsWhenTheWorktreeAndBranchAreAlreadyGone(t *testing.T) {
	node, _, folder, _ := resultWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("v2\n"), 0o600))
	commitOf(t, node, "pi: wip")
	head := gitRun(t, folder, "rev-parse", "HEAD")
	require.NoError(t, node.remove("proj", livePath, liveBranch))
	require.NoDirExists(t, folder)

	require.NoError(t, relayproto.RemoveWorktree(t.Context(), node.client, node.url, relayproto.RemoveWorktreeRequest{
		Repo: "proj", Path: livePath, Branch: liveBranch, ConfirmedHead: head,
	}), "the branch is already gone, so the confirmation has nothing to refuse")
}
