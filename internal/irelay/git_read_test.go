package irelay

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// refusedWith asserts that err is the node's refusal with the status and the code.
func refusedWith(t *testing.T, err error, status int, code relayproto.ErrorCode) {
	t.Helper()
	var remote *relayproto.RemoteError
	require.ErrorAs(t, err, &remote, "the node must refuse with a typed refusal")
	assert.Equal(t, status, remote.Status)
	assert.Equal(t, code, remote.Code)
}

// readOf reads one file of the worktree through the client, the way the master does.
func readOf(t *testing.T, node gitNode, file string) (relayproto.WorktreeFileResult, error) {
	t.Helper()
	return relayproto.WorktreeRead(t.Context(), node.client, node.url, relayproto.WorktreeFileRequest{Path: livePath, File: file})
}

// A text file of the worktree is read as its content, with a forward-slash relative path.
func TestReadReturnsTheTextOfAWorktreeFile(t *testing.T) {
	node, _, _ := liveWorktree(t)

	result, err := readOf(t, node, "app/main.txt")

	require.NoError(t, err)
	assert.Equal(t, "v1", result.Content)
}

// Every file the node cannot serve is refused before it is read: traversal, absolute paths, backslashes, colons, the
// empty path and the worktree itself.
func TestReadRefusesPathsThatLeaveTheWorktree(t *testing.T) {
	node, _, _ := liveWorktree(t)

	for _, file := range []string{"../escape.txt", "app/../../x", "/etc/passwd", `app\main.txt`, "C:x", "", "."} {
		_, err := readOf(t, node, file)
		var remote *relayproto.RemoteError
		require.ErrorAs(t, err, &remote, file)
		assert.Equal(t, http.StatusBadRequest, remote.Status, file)
		assert.Equal(t, relayproto.CodeInvalidPath, remote.Code, file)
	}
}

// A link inside the worktree that points outside it is never followed: the read is refused as outside the roots.
func TestReadRefusesASymlinkThatLeavesTheWorktree(t *testing.T) {
	node, _, folder := liveWorktree(t)
	secret := filepath.Join(t.TempDir(), "secret.txt")
	require.NoError(t, os.WriteFile(secret, []byte("outside"), 0o600))
	require.NoError(t, os.Symlink(secret, filepath.Join(folder, "link.txt")))

	_, err := readOf(t, node, "link.txt")

	refusedWith(t, err, http.StatusForbidden, relayproto.CodeOutsideRoots)
}

// A file over the size cap is refused, not cut, so the master never shows a partial file as if it were whole.
func TestReadRefusesAFileOverTheCap(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "big.txt"), bytes.Repeat([]byte("a"), int(relayproto.MaxReadFileBytes)+1), 0o600))

	_, err := readOf(t, node, "big.txt")

	refusedWith(t, err, http.StatusRequestEntityTooLarge, relayproto.CodeFileTooLarge)
}

// Content that is not UTF-8 text is refused as not text: the viewer and the editor show text only, as the local one does.
func TestReadRefusesBinaryContent(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "data.bin"), []byte{0xff, 0xfe, 0x00, 0x81}, 0o600))

	_, err := readOf(t, node, "data.bin")

	refusedWith(t, err, http.StatusUnprocessableEntity, relayproto.CodeNotText)
}

// A folder is not a file, and a missing file is not found.
func TestReadRefusesFoldersAndMissingFiles(t *testing.T) {
	node, _, _ := liveWorktree(t)

	_, folderErr := readOf(t, node, "app")
	refusedWith(t, folderErr, http.StatusBadRequest, relayproto.CodeNotAFile)

	_, missingErr := readOf(t, node, "nope.txt")
	refusedWith(t, missingErr, http.StatusNotFound, relayproto.CodeNotFound)
}

// A folder that is not a worktree of the node is never read through the worktree routes.
func TestReadRefusesAFolderThatIsNotAWorktree(t *testing.T) {
	node, _, _ := liveWorktree(t)
	plain := node.worktree("worktrees/demo/plain")
	require.NoError(t, os.MkdirAll(plain, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(plain, "a.txt"), []byte("a"), 0o600))

	_, err := relayproto.WorktreeRead(t.Context(), node.client, node.url, relayproto.WorktreeFileRequest{Path: "worktrees/demo/plain", File: "a.txt"})

	refusedWith(t, err, http.StatusNotFound, relayproto.CodeInvalidPath)
}

// The HEAD content is the committed version, whatever the working tree holds; a file git does not know has no content.
func TestBaseReturnsTheHeadContentOrNotFound(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("edited"), 0o600))

	head, err := relayproto.WorktreeBase(t.Context(), node.client, node.url, relayproto.WorktreeFileRequest{Path: livePath, File: "app/main.txt"})
	require.NoError(t, err)
	assert.True(t, head.Found)
	assert.Equal(t, "v1", head.Content)

	unknown, err := relayproto.WorktreeBase(t.Context(), node.client, node.url, relayproto.WorktreeFileRequest{Path: livePath, File: "new.txt"})
	require.NoError(t, err)
	assert.False(t, unknown.Found)
	assert.Empty(t, unknown.Content)
}

// The changes are the paths git status reports, with the kind and the staged and unstaged flags of the local view.
func TestChangesListsWhatGitStatusReports(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("edited"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "staged.txt"), []byte("s"), 0o600))
	gitRun(t, folder, "add", "staged.txt")
	require.NoError(t, os.WriteFile(filepath.Join(folder, "untracked.txt"), []byte("u"), 0o600))

	result, err := relayproto.WorktreeChanges(t.Context(), node.client, node.url, relayproto.WorktreePathRequest{Path: livePath})

	require.NoError(t, err)
	assert.ElementsMatch(t, []relayproto.WorktreeChange{
		{Path: "app/main.txt", Kind: relayproto.ChangeModified, Unstaged: true},
		{Path: "staged.txt", Kind: relayproto.ChangeAdded, Staged: true},
		{Path: "untracked.txt", Kind: relayproto.ChangeUntracked, Unstaged: true},
	}, result.Changes)
}

// The file list holds the tracked and the untracked files git does not ignore, and never an ignored one.
func TestFilesListsWhatGitDoesNotIgnore(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, ".gitignore"), []byte("*.log\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "ignored.log"), []byte("x"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "new.txt"), []byte("n"), 0o600))

	result, err := relayproto.WorktreeFiles(t.Context(), node.client, node.url, relayproto.WorktreePathRequest{Path: livePath})

	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"app/main.txt", "new.txt", ".gitignore"}, result.Files)
}

// The search reports the hits per file with 1-based line and column, skips the ignored and the binary files, and is
// case-insensitive unless asked otherwise.
func TestSearchReportsHitsWithLineAndColumn(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "notes.txt"), []byte("Needle one\nnone\nx needle two\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "bin.dat"), []byte("needle\x00needle"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, ".gitignore"), []byte("*.log\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "hidden.log"), []byte("needle"), 0o600))

	insensitive, err := searchOf(t, node, relayproto.WorktreeSearchRequest{Path: livePath, Text: "needle"})
	require.NoError(t, err)
	require.Len(t, insensitive.Files, 1, "only the text file that is not ignored matches")
	assert.Equal(t, "notes.txt", insensitive.Files[0].Path)
	assert.Equal(t, 2, insensitive.Files[0].Total)
	assert.Equal(t, []relayproto.SearchMatch{
		{Line: 1, Col: 1, Len: 6, Snippet: "Needle one"},
		{Line: 3, Col: 3, Len: 6, Snippet: "x needle two"},
	}, insensitive.Files[0].Matches)

	sensitive, err := searchOf(t, node, relayproto.WorktreeSearchRequest{Path: livePath, Text: "needle", CaseSensitive: true})
	require.NoError(t, err)
	assert.Equal(t, 1, sensitive.Files[0].Total)

	whole, err := searchOf(t, node, relayproto.WorktreeSearchRequest{Path: livePath, Text: "need", WholeWord: true})
	require.NoError(t, err)
	assert.Empty(t, whole.Files, "a whole-word search does not match inside a word")
}

// The regular expression mode compiles the text as RE2, and a text that does not compile is refused as an invalid request.
func TestSearchRegexModeAndInvalidPattern(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "r.txt"), []byte("abc123\n"), 0o600))

	result, err := searchOf(t, node, relayproto.WorktreeSearchRequest{Path: livePath, Text: `abc[0-9]+`, Regex: true})
	require.NoError(t, err)
	require.Len(t, result.Files, 1, "only r.txt matches: app/main.txt holds no abc")
	assert.Equal(t, []relayproto.SearchMatch{{Line: 1, Col: 1, Len: 6, Snippet: "abc123"}}, result.Files[0].Matches)

	_, err = searchOf(t, node, relayproto.WorktreeSearchRequest{Path: livePath, Text: "(", Regex: true})
	refusedWith(t, err, http.StatusBadRequest, relayproto.CodeInvalidRequest)
}

// The matches kept per file are capped; the total still counts every hit.
func TestSearchKeepsAtMostTheMatchesOfAFile(t *testing.T) {
	node, _, folder := liveWorktree(t)
	hits := relayproto.MaxSearchMatchesPerFile + 5
	require.NoError(t, os.WriteFile(filepath.Join(folder, "many.txt"), []byte(strings.Repeat("hit\n", hits)), 0o600))

	result, err := searchOf(t, node, relayproto.WorktreeSearchRequest{Path: livePath, Text: "hit"})

	require.NoError(t, err)
	var many relayproto.SearchFile
	for _, file := range result.Files {
		if file.Path == "many.txt" {
			many = file
		}
	}
	assert.Equal(t, hits, many.Total)
	assert.Len(t, many.Matches, relayproto.MaxSearchMatchesPerFile)
}

func searchOf(t *testing.T, node gitNode, in relayproto.WorktreeSearchRequest) (relayproto.WorktreeSearchResult, error) {
	t.Helper()
	return relayproto.WorktreeSearch(t.Context(), node.client, node.url, in)
}

// The image route serves the bytes of an image file, and a check answers without them.
func TestImageServesTheBytesOrOnlyChecks(t *testing.T) {
	node, _, folder := liveWorktree(t)
	png := []byte{0x89, 'P', 'N', 'G', 0x00, 0x01}
	require.NoError(t, os.WriteFile(filepath.Join(folder, "pic.png"), png, 0o600))

	served, err := relayproto.WorktreeImage(t.Context(), node.client, node.url, relayproto.WorktreeImageRequest{Path: livePath, File: "pic.png"})
	require.NoError(t, err)
	assert.Equal(t, png, served.Content)

	checked, err := relayproto.WorktreeImage(t.Context(), node.client, node.url, relayproto.WorktreeImageRequest{Path: livePath, File: "pic.png", CheckOnly: true})
	require.NoError(t, err)
	assert.Empty(t, checked.Content)

	_, err = relayproto.WorktreeImage(t.Context(), node.client, node.url, relayproto.WorktreeImageRequest{Path: livePath, File: "missing.png"})
	refusedWith(t, err, http.StatusNotFound, relayproto.CodeNotFound)
}

// An image over the cap is refused, whatever the check.
func TestImageRefusesAFileOverTheCap(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "huge.png"), bytes.Repeat([]byte("a"), int(relayproto.MaxReadImageBytes)+1), 0o600))

	_, err := relayproto.WorktreeImage(t.Context(), node.client, node.url, relayproto.WorktreeImageRequest{Path: livePath, File: "huge.png", CheckOnly: true})

	refusedWith(t, err, http.StatusRequestEntityTooLarge, relayproto.CodeFileTooLarge)
}
