package irelay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGitCreateTwiceReturnsTheExistingWorktree(t *testing.T) {
	node := startGitNode(t)
	master := newMasterRepo(t)
	commitFile(t, master, "app/main.txt", "v1")
	_, err := node.upload("proj", "refs/heads/main", bundleOf(t, master, "refs/heads/main"))
	require.NoError(t, err)

	first, err := node.create("proj", "iwf/again-1", "worktrees/demo/again")
	require.NoError(t, err)
	second, err := node.create("proj", "iwf/again-1", "worktrees/demo/again")

	require.NoError(t, err, "a retry after a lost answer finds the worktree it asked for")
	assert.Equal(t, first, second, "the retry answers the existing worktree in the same shape")
	assert.Equal(t, []string{node.worktree("worktrees/demo/again")}, registeredWorktrees(t, node.cache("proj")), "no second worktree is registered")
}

func TestGitCreateFailureLeavesNoFolderWorktreeOrBranch(t *testing.T) {
	const branch, path = "iwf/fail-1", "worktrees/demo/fail"
	roots := testRoots(t)
	root := roots.Dirs()[0]
	handler := NewGitHandler(roots, DefaultLimits(), discardLogger())
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	frame := frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"})
	rec := directPost(t, handler.receiveBundle, relayproto.GitBundlePath, append(frame, bundleOf(t, master, "refs/heads/main")...))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	cache := filepath.Join(root, cacheDirName, "proj.git")
	createBody, err := json.Marshal(relayproto.CreateWorktreeRequest{Repo: "proj", BaseRef: "refs/heads/main", Branch: branch, Path: path})
	require.NoError(t, err)

	t.Run("failure after the worktree is added is rolled back", func(t *testing.T) {
		handler.failpoint = func(step string) error {
			if step == "added" {
				return errors.New("simulated failure after the worktree was added")
			}
			return nil
		}
		t.Cleanup(func() { handler.failpoint = nil })

		rec := directPost(t, handler.createWorktree, relayproto.GitWorktreeCreatePath, createBody)

		require.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.NoDirExists(t, filepath.Join(root, filepath.FromSlash(path)), "the worktree folder is removed")
		assert.NoDirExists(t, filepath.Join(root, "worktrees"), "the parent folders this call created are removed")
		assert.NotContains(t, registeredWorktrees(t, cache), filepath.Join(root, filepath.FromSlash(path)), "the worktree registration is dropped")
		assert.False(t, gitOK(cache, "show-ref", "--verify", "--quiet", branchRef(branch)), "the task branch is removed")
	})
	t.Run("a retry after the rollback starts clean and succeeds", func(t *testing.T) {
		handler.failpoint = nil

		rec := directPost(t, handler.createWorktree, relayproto.GitWorktreeCreatePath, createBody)

		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.DirExists(t, filepath.Join(root, filepath.FromSlash(path)))
	})
	t.Run("parent folders that existed before the call are kept", func(t *testing.T) {
		const other = "worktrees/keep/fail"
		keep := filepath.Join(root, "worktrees", "keep")
		require.NoError(t, os.MkdirAll(keep, 0o750))
		handler.failpoint = func(step string) error {
			if step == "added" {
				return errors.New("simulated failure after the worktree was added")
			}
			return nil
		}
		t.Cleanup(func() { handler.failpoint = nil })
		body, err := json.Marshal(relayproto.CreateWorktreeRequest{Repo: "proj", BaseRef: "refs/heads/main", Branch: "iwf/keep-1", Path: other})
		require.NoError(t, err)

		rec := directPost(t, handler.createWorktree, relayproto.GitWorktreeCreatePath, body)

		require.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.DirExists(t, keep, "a folder the call did not create is left alone")
		_, statErr := os.Stat(filepath.Join(keep, "fail"))
		assert.True(t, errors.Is(statErr, fs.ErrNotExist), "the worktree folder is gone")
	})
}

func TestGitInternalFailureAnswersGenericallyAndLogsTheDetail(t *testing.T) {
	var logs bytes.Buffer
	roots := testRoots(t)
	root := roots.Dirs()[0]
	handler := NewGitHandler(roots, DefaultLimits(), slog.New(slog.NewTextHandler(&logs, nil)))
	master := newMasterRepo(t)
	commitFile(t, master, "a.txt", "1")
	frame := frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"})
	rec := directPost(t, handler.receiveBundle, relayproto.GitBundlePath, append(frame, bundleOf(t, master, "refs/heads/main")...))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	handler.failpoint = func(string) error {
		return fmt.Errorf("simulated failure in %s: fatal: leaked-stderr-detail", root)
	}
	createBody, err := json.Marshal(relayproto.CreateWorktreeRequest{Repo: "proj", BaseRef: "refs/heads/main", Branch: "iwf/boom-1", Path: "worktrees/demo/boom"})
	require.NoError(t, err)

	rec = directPost(t, handler.createWorktree, relayproto.GitWorktreeCreatePath, createBody)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	body := rec.Body.String()
	assert.NotContains(t, body, "leaked-stderr-detail", "git stderr never reaches the master")
	assert.NotContains(t, body, "fatal", "git stderr never reaches the master")
	assert.NotContains(t, body, root, "absolute node paths never reach the master")
	requireAnswerCode(t, rec, relayproto.CodeInternal)
	assert.Contains(t, logs.String(), "leaked-stderr-detail", "the node log keeps the detail")
	assert.Contains(t, logs.String(), "level=ERROR")
}

func TestGitRefusalsDoNotEchoGitStderrOrNodePaths(t *testing.T) {
	roots := testRoots(t)
	root := roots.Dirs()[0]
	handler := NewGitHandler(roots, DefaultLimits(), discardLogger())
	frame := frameOf(t, relayproto.BundleHeader{Repo: "proj", Ref: "refs/heads/main"})

	rec := directPost(t, handler.receiveBundle, relayproto.GitBundlePath, append(frame, []byte("not a bundle")...))

	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.NotContains(t, rec.Body.String(), "error:", "git's own message stays on the node")
	assert.NotContains(t, rec.Body.String(), root)
	requireAnswerCode(t, rec, relayproto.CodeBundleInvalid)
}
