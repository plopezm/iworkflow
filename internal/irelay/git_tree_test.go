package irelay

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// treeOf lists dir of the worktree at path through the client, the way the master does.
func treeOf(t *testing.T, node gitNode, path string, dir string) relayproto.WorktreeTreeResult {
	t.Helper()
	result, err := relayproto.WorktreeTree(t.Context(), node.client, node.url, relayproto.WorktreeTreeRequest{Path: path, Dir: dir})
	require.NoError(t, err)
	return result
}

// rawTree sends body to the tree route and returns the status and the refusal, for requests the client would not send.
func (n gitNode) rawTree(t *testing.T, body string) (int, relayproto.ErrorResponse) {
	t.Helper()
	return n.rawPost(t, relayproto.GitWorktreeTreePath, fmt.Sprint(relayproto.ProtocolVersion), []byte(body))
}

// The listing has one level: the directories first, then the files, both sorted without case, and the git metadata is
// never listed. Paths are relative to the worktree with forward slashes, whatever the OS.
func TestTreeListsOneLevelDirectoriesFirstAndHidesGit(t *testing.T) {
	node, _, folder := liveWorktree(t)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "b.txt"), []byte("b"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "A.txt"), []byte("a"), 0o600))

	root := treeOf(t, node, livePath, "")

	assert.Equal(t, []relayproto.TreeEntry{
		{Name: "app", Path: "app", Directory: true},
		{Name: "A.txt", Path: "A.txt"},
		{Name: "b.txt", Path: "b.txt"},
	}, root.Entries)

	nested := treeOf(t, node, livePath, "app")
	assert.Equal(t, []relayproto.TreeEntry{{Name: "main.txt", Path: "app/main.txt"}}, nested.Entries)
}

// Every path the node cannot serve is refused before anything is read: traversal, absolute paths, backslashes and the
// unknown fields a client would not send.
func TestTreeRefusesPathsThatLeaveTheWorktree(t *testing.T) {
	node, _, _ := liveWorktree(t)

	for _, body := range []string{
		`{"path":"` + livePath + `","dir":"../.."}`,
		`{"path":"` + livePath + `","dir":"/etc"}`,
		`{"path":"` + livePath + `","dir":"app\\..\\.."}`,
		`{"path":"../escape","dir":""}`,
	} {
		status, body := node.rawTree(t, body)
		assert.Equal(t, http.StatusBadRequest, status, body.Message)
		assert.Equal(t, relayproto.CodeInvalidPath, body.Code)
	}

	status, body := node.rawTree(t, `{"path":"`+livePath+`","dir":"","extra":true}`)
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, relayproto.CodeInvalidRequest, body.Code)
}

// A symbolic link is never followed out of the worktree. A link that leaves the worktree is not listed, and listing the
// link itself is refused, whether it points at another folder of the root or outside every root.
func TestTreeNeverFollowsASymlinkOutOfTheWorktree(t *testing.T) {
	node, _, folder := liveWorktree(t)
	sibling := node.worktree("plain/folder")
	require.NoError(t, os.MkdirAll(sibling, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(sibling, "secret.txt"), []byte("s"), 0o600))
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "other.txt"), []byte("o"), 0o600))
	require.NoError(t, os.Symlink(sibling, filepath.Join(folder, "inside-root")))
	require.NoError(t, os.Symlink(outside, filepath.Join(folder, "outside-roots")))

	root := treeOf(t, node, livePath, "")
	for _, entry := range root.Entries {
		assert.NotContains(t, []string{"inside-root", "outside-roots"}, entry.Name, "a link that leaves the worktree is not listed")
	}

	for _, link := range []string{"inside-root", "outside-roots"} {
		status, body := node.rawTree(t, `{"path":"`+livePath+`","dir":"`+link+`"}`)
		assert.Equal(t, http.StatusForbidden, status, link)
		assert.Equal(t, relayproto.CodeOutsideRoots, body.Code, link)
	}
}

// A folder listed beyond the cap is refused with too_many_entries, so a master never shows a partial folder; a folder
// exactly at the cap is listed.
func TestTreeIsBoundedByTheEntryCap(t *testing.T) {
	node, _, folder := liveWorktree(t)
	big := filepath.Join(folder, "big")
	require.NoError(t, os.MkdirAll(big, 0o750))
	for i := range relayproto.MaxTreeEntries {
		require.NoError(t, os.WriteFile(filepath.Join(big, fmt.Sprintf("f%05d", i)), nil, 0o600))
	}

	atCap := treeOf(t, node, livePath, "big")
	assert.Len(t, atCap.Entries, relayproto.MaxTreeEntries)

	require.NoError(t, os.WriteFile(filepath.Join(big, "one-more"), nil, 0o600))
	status, body := node.rawTree(t, `{"path":"`+livePath+`","dir":"big"}`)
	assert.Equal(t, http.StatusRequestEntityTooLarge, status)
	assert.Equal(t, relayproto.CodeTooManyEntries, body.Code)
}

// Only a task worktree of this node is listed: a plain folder inside the roots, the root itself and the reserved cache
// folder are refused.
func TestTreeRefusesWhatIsNotATaskWorktree(t *testing.T) {
	node, _, _ := liveWorktree(t)
	require.NoError(t, os.MkdirAll(node.worktree("plain/folder"), 0o750))

	status, body := node.rawTree(t, `{"path":"plain/folder","dir":""}`)
	assert.Equal(t, http.StatusNotFound, status)
	assert.Equal(t, relayproto.CodeInvalidPath, body.Code)

	status, body = node.rawTree(t, `{"path":"","dir":""}`)
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, relayproto.CodeInvalidPath, body.Code)

	status, body = node.rawTree(t, `{"path":"`+cacheDirName+`","dir":""}`)
	assert.Equal(t, http.StatusBadRequest, status)
	assert.Equal(t, relayproto.CodeInvalidPath, body.Code)
}
