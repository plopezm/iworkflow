package irelay

import (
	"bytes"
	"fmt"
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

// writeBulkFiles writes n small files of content into a new folder under folder, so a test can reach a cap.
func writeBulkFiles(t *testing.T, folder string, sub string, n int, content string) {
	t.Helper()
	dir := filepath.Join(folder, sub)
	require.NoError(t, os.MkdirAll(dir, 0o750))
	for i := range n {
		require.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%06d.txt", i)), []byte(content), 0o600))
	}
}

// commitInWorktree stages and commits everything in the worktree folder, with an identity given on the command line.
func commitInWorktree(t *testing.T, folder string, message string) {
	t.Helper()
	gitRun(t, folder, "add", "-A")
	gitRun(t, folder, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-qm", message)
}

// A search does not read through a folder of the worktree that a link replaced: the file git lists under the folder is
// reached only through the link, and it is not searched.
func TestSearchDoesNotReadThroughALinkedFolder(t *testing.T) {
	node, _, folder := liveWorktree(t)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "main.txt"), []byte("needle outside\n"), 0o600))
	require.NoError(t, os.RemoveAll(filepath.Join(folder, "app")))
	require.NoError(t, os.Symlink(outside, filepath.Join(folder, "app")))

	result, err := searchOf(t, node, relayproto.WorktreeSearchRequest{Path: livePath, Text: "needle"})

	require.NoError(t, err)
	assert.Empty(t, result.Files, "a file reached through a link out of the worktree is not searched")
}

// A master that asks for a cut list (the opt-in) gets the first changes of it, flagged Truncated, so one answer never grows
// without a bound and the master can tell a complete list from a cut one.
func TestChangesReportsTruncatedOverTheCapWhenAsked(t *testing.T) {
	node, _, folder := liveWorktree(t)
	writeBulkFiles(t, folder, "bulk", relayproto.MaxWorktreeFiles+1, "x")

	result, err := relayproto.WorktreeChangesAllowingTruncated(t.Context(), node.client, node.url, relayproto.WorktreePathRequest{Path: livePath})

	require.NoError(t, err)
	assert.True(t, result.Truncated)
	assert.Len(t, result.Changes, relayproto.MaxWorktreeFiles)
}

// A master built before the Truncated field reads the answer as a complete list, so the node refuses a cut list unless the
// master asks for it: the answer is a refusal, never a list that looks whole.
func TestChangesRefusesALongListWithoutTheOptIn(t *testing.T) {
	node, _, folder := liveWorktree(t)
	writeBulkFiles(t, folder, "bulk", relayproto.MaxWorktreeFiles+1, "x")

	_, err := relayproto.WorktreeChanges(t.Context(), node.client, node.url, relayproto.WorktreePathRequest{Path: livePath})

	refusedWith(t, err, http.StatusRequestEntityTooLarge, relayproto.CodeTooManyEntries)
}

// A worktree at the cap is listed whole and is not truncated.
func TestChangesAtTheCapIsNotTruncated(t *testing.T) {
	node, _, folder := liveWorktree(t)
	writeBulkFiles(t, folder, "bulk", relayproto.MaxWorktreeFiles-1, "x")

	result, err := relayproto.WorktreeChanges(t.Context(), node.client, node.url, relayproto.WorktreePathRequest{Path: livePath})

	require.NoError(t, err)
	assert.False(t, result.Truncated)
	assert.Len(t, result.Changes, relayproto.MaxWorktreeFiles-1)
}

// The file listing refuses a worktree over its cap, and so does the search that lists the same files.
func TestFilesRefusesAWorktreeOverTheCap(t *testing.T) {
	node, _, folder := liveWorktree(t)
	writeBulkFiles(t, folder, "bulk", relayproto.MaxWorktreeFiles+1, "x")

	_, err := relayproto.WorktreeFiles(t.Context(), node.client, node.url, relayproto.WorktreePathRequest{Path: livePath})

	refusedWith(t, err, http.StatusRequestEntityTooLarge, relayproto.CodeTooManyEntries)
}

// A search that hits more files than it reports keeps the first ones and says it was truncated.
func TestSearchStopsAtTheFileCapAndSaysSo(t *testing.T) {
	node, _, folder := liveWorktree(t)
	writeBulkFiles(t, folder, "hits", relayproto.MaxSearchFiles+1, "needle\n")

	result, err := searchOf(t, node, relayproto.WorktreeSearchRequest{Path: livePath, Text: "needle"})

	require.NoError(t, err)
	assert.Len(t, result.Files, relayproto.MaxSearchFiles)
	assert.True(t, result.Truncated)
}

// Only a path that HEAD does not hold means there is no baseline. Any other failure of git is an error, so a broken
// repository is never shown as a file without a committed version.
func TestBaseFailsWhenGitCannotReadHEAD(t *testing.T) {
	node, _, folder := liveWorktree(t)
	gitRun(t, folder, "symbolic-ref", "HEAD", "refs/heads/does-not-exist")

	base, err := relayproto.WorktreeBase(t.Context(), node.client, node.url, relayproto.WorktreeFileRequest{Path: livePath, File: "app/main.txt"})

	refusedWith(t, err, http.StatusInternalServerError, relayproto.CodeInternal)
	assert.False(t, base.Found, "an unreadable HEAD is not a file without a baseline")
}

// A committed file over the cap is refused, as the read route refuses one, and not sent cut.
func TestBaseRefusesACommittedFileOverTheCap(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "big.txt"), bytes.Repeat([]byte("a"), int(relayproto.MaxReadFileBytes)+1), 0o600))
	commitInWorktree(t, folder, "big")

	_, err := relayproto.WorktreeBase(t.Context(), node.client, node.url, relayproto.WorktreeFileRequest{Path: livePath, File: "big.txt"})

	refusedWith(t, err, http.StatusRequestEntityTooLarge, relayproto.CodeFileTooLarge)
}

// A committed file that is not UTF-8 text is refused as not text, as the read route refuses it.
func TestBaseRefusesACommittedFileThatIsNotText(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "data.bin"), []byte{0xff, 0xfe, 0x00, 0x81}, 0o600))
	commitInWorktree(t, folder, "binary")

	_, err := relayproto.WorktreeBase(t.Context(), node.client, node.url, relayproto.WorktreeFileRequest{Path: livePath, File: "data.bin"})

	refusedWith(t, err, http.StatusUnprocessableEntity, relayproto.CodeNotText)
}

// The status parser reads the new path of a rename or a copy and skips the original path that follows it, so the original
// is never listed as a change of its own.
func TestParseWorktreeStatusReadsTheNewPathOfARenameOrCopy(t *testing.T) {
	output := "R  new.txt\x00old.txt\x00RM moved.txt\x00was.txt\x00C  copy.txt\x00source.txt\x00 M kept.txt\x00"

	assert.Equal(t, []relayproto.WorktreeChange{
		{Path: "new.txt", Kind: relayproto.ChangeRenamed, Staged: true},
		{Path: "moved.txt", Kind: relayproto.ChangeRenamed, Staged: true, Unstaged: true},
		{Path: "copy.txt", Kind: relayproto.ChangeRenamed, Staged: true},
		{Path: "kept.txt", Kind: relayproto.ChangeModified, Unstaged: true},
	}, parseStatusOf(t, output))
}

// The status parser reports conflicted, added-and-conflicted, deleted in the worktree and deleted in the index, with the
// staged and unstaged flags git gives them.
func TestParseWorktreeStatusKindsOfConflictedAndDeletedPaths(t *testing.T) {
	output := "UU both.txt\x00AA added-both.txt\x00DD gone-both.txt\x00AU added-us.txt\x00 D removed.txt\x00D  staged-removed.txt\x00"

	assert.Equal(t, []relayproto.WorktreeChange{
		{Path: "both.txt", Kind: relayproto.ChangeConflicted, Staged: true, Unstaged: true},
		{Path: "added-both.txt", Kind: relayproto.ChangeConflicted, Staged: true, Unstaged: true},
		{Path: "gone-both.txt", Kind: relayproto.ChangeConflicted, Staged: true, Unstaged: true},
		{Path: "added-us.txt", Kind: relayproto.ChangeConflicted, Staged: true, Unstaged: true},
		{Path: "removed.txt", Kind: relayproto.ChangeDeleted, Unstaged: true},
		{Path: "staged-removed.txt", Kind: relayproto.ChangeDeleted, Staged: true},
	}, parseStatusOf(t, output))
}

// The base content is the committed bytes as git wrote them: the last newline of the file is kept, not trimmed away.
func TestBaseKeepsTheTrailingNewlineOfTheCommittedContent(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "app", "main.txt"), []byte("v1\n"), 0o600))
	commitInWorktree(t, folder, "newline")

	head, err := relayproto.WorktreeBase(t.Context(), node.client, node.url, relayproto.WorktreeFileRequest{Path: livePath, File: "app/main.txt"})

	require.NoError(t, err)
	assert.True(t, head.Found)
	assert.Equal(t, "v1\n", head.Content)
}

// A file an agent just created exists on disk and not in HEAD, whether git knows it yet (staged) or not (untracked). git words
// that differently from a path that exists nowhere ("exists on disk, but not in 'HEAD'"), and both mean there is no baseline:
// the viewer shows the file as new, it must not fail.
func TestBaseOfAFileThatExistsOnDiskButNotInHEADHasNoBaseline(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "created.txt"), []byte("new"), 0o600))

	untracked, err := relayproto.WorktreeBase(t.Context(), node.client, node.url, relayproto.WorktreeFileRequest{Path: livePath, File: "created.txt"})
	require.NoError(t, err, "an untracked file has no baseline, it is not an error")
	assert.False(t, untracked.Found)
	assert.Empty(t, untracked.Content)

	gitRun(t, folder, "add", "created.txt")

	staged, err := relayproto.WorktreeBase(t.Context(), node.client, node.url, relayproto.WorktreeFileRequest{Path: livePath, File: "created.txt"})
	require.NoError(t, err, "a staged new file has no committed version yet")
	assert.False(t, staged.Found)
	assert.Empty(t, staged.Content)
}

// A folder of HEAD has no text to show: the base route refuses it, and does not answer the tree listing git prints for it
// as if it were the content of a file.
func TestBaseRefusesAFolderInsteadOfListingIt(t *testing.T) {
	node, _, _ := liveWorktree(t)

	base, err := relayproto.WorktreeBase(t.Context(), node.client, node.url, relayproto.WorktreeFileRequest{Path: livePath, File: "app"})

	refusedWith(t, err, http.StatusBadRequest, relayproto.CodeInvalidPath)
	assert.False(t, base.Found)
	assert.Empty(t, base.Content, "the tree listing of the folder is never sent")
}
