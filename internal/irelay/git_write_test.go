package irelay

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// writeOf sends one write of file in the live worktree, checked against version and overwrite.
func writeOf(t *testing.T, node gitNode, file string, content string, version string, overwrite string) (relayproto.WorktreeWriteResult, error) {
	t.Helper()
	return relayproto.WorktreeWrite(t.Context(), node.client, node.url, relayproto.WorktreeWriteRequest{
		Path: livePath, File: file, Content: content, Version: version, Overwrite: overwrite,
	})
}

// snapshot records every entry under dir: the content of each file, the target of each link and each folder. A test
// compares two snapshots to see any change a refused write could have made. Links are not followed. The node's cache is
// left out: git writes there while the walk runs, and a write never reaches it. An entry that vanishes during the walk is
// skipped.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.NoError(t, filepath.WalkDir(dir, func(path string, _ fs.DirEntry, walkErr error) error {
		if errors.Is(walkErr, fs.ErrNotExist) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if rel == cacheDirName {
			return filepath.SkipDir
		}
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			out[rel] = "link:" + target
		case info.IsDir():
			out[rel] = "dir"
		default:
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			out[rel] = string(data)
		}
		return nil
	}))
	return out
}

// readText returns the content of the file at path.
func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

// A save replaces the file when the file on disk is still the version the editor loaded, and keeps the mode of the file.
func TestWriteReplacesTheFileWhenItIsTheVersionTheEditorLoaded(t *testing.T) {
	node, _, folder := liveWorktree(t)
	target := filepath.Join(folder, "app", "main.txt")
	require.NoError(t, os.Chmod(target, 0o640))

	result, err := writeOf(t, node, "app/main.txt", "v2", relayproto.FileVersion("v1"), "")

	require.NoError(t, err)
	assert.False(t, result.Conflict)
	assert.Equal(t, "v2", readText(t, target))
	info, err := os.Stat(target)
	require.NoError(t, err)
	assert.Equal(t, fs.FileMode(0o640), info.Mode().Perm(), "the file keeps its mode")
	leftovers, err := filepath.Glob(filepath.Join(folder, "app", ".tmp-edit-*"))
	require.NoError(t, err)
	assert.Empty(t, leftovers, "the temporary file of the write is renamed away")
}

// A file that changed on the node since the editor loaded it is a conflict: nothing is written, and the answer names the
// version on disk so the editor can offer to overwrite it.
func TestWriteRefusesAFileThatChangedAndWritesNothing(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("agent"), 0o600))
	before := snapshot(t, folder)

	result, err := writeOf(t, node, "app/main.txt", "mine", relayproto.FileVersion("v1"), "")

	require.NoError(t, err)
	assert.True(t, result.Conflict)
	assert.Equal(t, relayproto.FileVersion("agent"), result.Version)
	assert.Equal(t, before, snapshot(t, folder))
}

// The user may overwrite exactly the version on disk; any other overwrite version is still a conflict and writes nothing.
func TestWriteOverwritesOnlyTheVersionOnDiskThatTheUserChose(t *testing.T) {
	node, _, folder := liveWorktree(t)
	target := filepath.Join(folder, "app", "main.txt")
	require.NoError(t, os.WriteFile(target, []byte("agent"), 0o600))

	wrong, err := writeOf(t, node, "app/main.txt", "mine", relayproto.FileVersion("v1"), relayproto.FileVersion("other"))
	require.NoError(t, err)
	assert.True(t, wrong.Conflict, "an overwrite of another version is refused")
	assert.Equal(t, "agent", readText(t, target))

	chosen, err := writeOf(t, node, "app/main.txt", "mine", relayproto.FileVersion("v1"), relayproto.FileVersion("agent"))
	require.NoError(t, err)
	assert.False(t, chosen.Conflict)
	assert.Equal(t, "mine", readText(t, target))
}

// A save without a loaded version cannot prove the file is unchanged, so it is refused, as a local save refuses it.
func TestWriteWithoutALoadedVersionIsAConflict(t *testing.T) {
	node, _, folder := liveWorktree(t)
	before := snapshot(t, folder)

	result, err := writeOf(t, node, "app/main.txt", "mine", "", "")

	require.NoError(t, err)
	assert.True(t, result.Conflict)
	assert.Equal(t, before, snapshot(t, folder))
}

// A retry of a save whose content is already on disk is a no-op: the file holds the draft, so the save succeeds without a
// conflict and without touching the file. A save that failed after the write (its commit failed) is retried this way.
func TestWriteOfTheContentAlreadyOnDiskIsANoOp(t *testing.T) {
	node, _, folder := liveWorktree(t)
	target := filepath.Join(folder, "app", "main.txt")
	require.NoError(t, os.WriteFile(target, []byte("mine"), 0o600))
	past := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	require.NoError(t, os.Chtimes(target, past, past))

	result, err := writeOf(t, node, "app/main.txt", "mine", relayproto.FileVersion("v1"), "")

	require.NoError(t, err)
	assert.False(t, result.Conflict, "a file that already holds the content is not a conflict")
	info, err := os.Stat(target)
	require.NoError(t, err)
	assert.True(t, info.ModTime().Equal(past), "the file is not rewritten when its content is already the one saved")
	assert.Equal(t, "mine", readText(t, target))
}

// Every path that leaves the worktree, names git internals or is not a file is refused before anything is written, and the
// node root does not change.
func TestWriteRefusesPathsThatLeaveTheWorktreeOrNameGitInternals(t *testing.T) {
	node, root, _ := liveWorktree(t)
	before := snapshot(t, root)
	for _, file := range []string{"../escape.txt", "app/../../x", "/etc/passwd", `app\main.txt`, "C:x", "", ".", ".git", ".git/config", "app/.git", "app/.git/x"} {
		_, err := writeOf(t, node, file, "x", relayproto.FileVersion("v1"), "")
		refusedWith(t, err, http.StatusBadRequest, relayproto.CodeInvalidPath)
		assert.Equal(t, before, snapshot(t, root), "%q must change nothing", file)
	}
}

// A file link that points outside the worktree is never followed: the write is refused and the target keeps its content.
func TestWriteRefusesAFileLinkThatLeavesTheWorktree(t *testing.T) {
	node, root, folder := liveWorktree(t)
	secret := filepath.Join(t.TempDir(), "secret.txt")
	require.NoError(t, os.WriteFile(secret, []byte("outside"), 0o600))
	require.NoError(t, os.Symlink(secret, filepath.Join(folder, "link.txt")))
	before := snapshot(t, root)

	_, err := writeOf(t, node, "link.txt", "x", relayproto.FileVersion("outside"), "")

	refusedWith(t, err, http.StatusForbidden, relayproto.CodeOutsideRoots)
	assert.Equal(t, "outside", readText(t, secret))
	assert.Equal(t, before, snapshot(t, root))
}

// A folder link on the path that leaves the worktree is refused, even though the file name itself is a plain one.
func TestWriteRefusesAFolderLinkThatLeavesTheWorktree(t *testing.T) {
	node, root, folder := liveWorktree(t)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "s.txt"), []byte("outside"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(folder, "outdir")))
	before := snapshot(t, root)

	_, err := writeOf(t, node, "outdir/s.txt", "x", relayproto.FileVersion("outside"), "")

	refusedWith(t, err, http.StatusForbidden, relayproto.CodeOutsideRoots)
	assert.Equal(t, "outside", readText(t, filepath.Join(outside, "s.txt")))
	assert.Equal(t, before, snapshot(t, root))
}

// A link inside the worktree whose target is git's own metadata is refused: it names the .git component after resolution.
func TestWriteRefusesALinkIntoGitInternals(t *testing.T) {
	node, root, folder := liveWorktree(t)
	require.NoError(t, os.Symlink(filepath.Join(folder, ".git"), filepath.Join(folder, "link-git")))
	before := snapshot(t, root)

	_, err := writeOf(t, node, "link-git", "x", relayproto.FileVersion(readText(t, filepath.Join(folder, ".git"))), "")

	refusedWith(t, err, http.StatusBadRequest, relayproto.CodeInvalidPath)
	assert.Equal(t, before, snapshot(t, root))
}

// A file the editor could not send in full is refused as too large, and the file keeps its content.
func TestWriteRefusesContentOverTheCap(t *testing.T) {
	node, root, _ := liveWorktree(t)
	before := snapshot(t, root)

	_, err := writeOf(t, node, "app/main.txt", strings.Repeat("a", int(relayproto.MaxWriteFileBytes)+1), relayproto.FileVersion("v1"), "")

	refusedWith(t, err, http.StatusRequestEntityTooLarge, relayproto.CodeFileTooLarge)
	assert.Equal(t, before, snapshot(t, root))
}

// A file that is already over the cap is refused before the version is compared, and is not overwritten.
func TestWriteRefusesAnExistingFileOverTheCap(t *testing.T) {
	node, root, folder := liveWorktree(t)
	big := strings.Repeat("b", int(relayproto.MaxReadFileBytes)+1)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "big.txt"), []byte(big), 0o600))
	before := snapshot(t, root)

	_, err := writeOf(t, node, "big.txt", "small", relayproto.FileVersion(big), "")

	refusedWith(t, err, http.StatusRequestEntityTooLarge, relayproto.CodeFileTooLarge)
	assert.Equal(t, before, snapshot(t, root))
}

// A write never creates a file: a missing file is not found, and nothing appears on the node.
func TestWriteNeverCreatesAFile(t *testing.T) {
	node, root, _ := liveWorktree(t)
	before := snapshot(t, root)

	_, err := writeOf(t, node, "new.txt", "x", relayproto.FileVersion(""), "")

	refusedWith(t, err, http.StatusNotFound, relayproto.CodeNotFound)
	assert.Equal(t, before, snapshot(t, root))
}

// A folder is not a file, and a folder that is not a worktree of the node is never written through the worktree routes.
func TestWriteRefusesFoldersAndPlainFolders(t *testing.T) {
	node, root, folder := liveWorktree(t)
	_, folderErr := writeOf(t, node, "app", "x", relayproto.FileVersion(""), "")
	refusedWith(t, folderErr, http.StatusBadRequest, relayproto.CodeNotAFile)

	plain := filepath.Join(folder, "..", "plain")
	require.NoError(t, os.MkdirAll(plain, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(plain, "a.txt"), []byte("a"), 0o600))
	before := snapshot(t, root)
	_, err := relayproto.WorktreeWrite(t.Context(), node.client, node.url, relayproto.WorktreeWriteRequest{
		Path: "worktrees/demo/plain", File: "a.txt", Content: "x", Version: relayproto.FileVersion("a"),
	})
	refusedWith(t, err, http.StatusNotFound, relayproto.CodeInvalidPath)
	assert.Equal(t, before, snapshot(t, root))
}

// The request body is not capped at the 64 KiB of the other git routes: a file at the cap whose JSON escapes it many times
// over is written in full.
func TestWriteAcceptsAFileAtTheCapWhoseJSONIsLarge(t *testing.T) {
	node, _, folder := liveWorktree(t)
	content := strings.Repeat("\"\n", 512*1024)

	result, err := writeOf(t, node, "app/main.txt", content, relayproto.FileVersion("v1"), "")

	require.NoError(t, err)
	assert.False(t, result.Conflict)
	assert.Equal(t, content, readText(t, filepath.Join(folder, "app", "main.txt")))
}
