package bots_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// gitIn runs git in dir with a fixed identity, so commits do not depend on the host's configuration.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-C", dir}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	require.NoError(t, err, string(out))
}

// A text name with a line break is refused: the list shows one source per line, and a name cannot add a line to it.
func TestKnowledgeTextNameWithALineBreakIsRefused(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "text", "name": "first\n- forged source", "content": "alpha"})
	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrInvalidKnowledge)

	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Equal(t, "no knowledge sources", listed, "a refused name stores nothing")
}

// A page that redirects is recorded at the address it ends at, because that is the page whose text was ingested.
func TestKnowledgeURLIsRecordedAtItsFinalAddressAfterRedirects(t *testing.T) {
	srv := webServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		webText("alpha redirected")(w, r)
	})
	env := newKnowledgeEnv(t, allowServer(t, srv), nil)
	ctx := context.Background()

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "url", "url": lanURL(srv.URL + "/start")})
	require.NoError(t, err)
	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Contains(t, listed, "url: http://"+lanHost+":", "the source is recorded with its address")
	assert.Contains(t, listed, "/final", "the source names the page that was read")
	assert.NotContains(t, listed, "/start", "the requested address is not the source")
}

// The source limit is checked before the page is requested: a refused add never reaches the network.
func TestKnowledgeAddIsRefusedAtTheSourceLimitBeforeFetching(t *testing.T) {
	hits := 0
	srv := webServer(t, func(w http.ResponseWriter, r *http.Request) {
		hits++
		webText("alpha")(w, r)
	})
	env := newKnowledgeEnv(t, allowServer(t, srv), nil)
	ctx := context.Background()
	for i := 0; i < models.MaxKnowledgeSources; i++ {
		_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "text", "name": fmt.Sprintf("note %02d", i), "content": "alpha"})
		require.NoError(t, err)
	}

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "url", "url": lanURL(srv.URL + "/extra")})
	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrKnowledgeLimit)
	assert.Zero(t, hits, "the page is not requested when the bot has no room for it")
}

// The cause of a failed embedding is kept in the result, scrubbed of nothing that is not a secret, so the user can act on it.
func TestKnowledgeEmbeddingFailureKeepsItsCause(t *testing.T) {
	env := buildKnowledgeEnvWith(t, failingEmbedders{}, tools.WebConfig{}, nil, nil)
	ctx := context.Background()

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "text", "name": "Note", "content": "alpha"})
	require.NoError(t, err, "a failing embeddings endpoint does not fail the ingest")
	assert.Contains(t, out, "keyword search only: the embeddings failed: ")
	assert.Contains(t, out, "embeddings endpoint down")
}

// A folder keeps one memory per file: a search names the file its text came from.
func TestKnowledgeFolderSearchNamesTheFileItCameFrom(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "docs")
	putFile(t, filepath.Join(dir, "a.md"), "alpha first")
	putFile(t, filepath.Join(dir, "sub", "b.md"), "alpha second")
	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.NoError(t, err)

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha first"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha first")
	assert.Contains(t, found, "a.md", "the hit names its file")
	found, err = env.call(ctx, "memory_search", map[string]any{"query": "alpha second"})
	require.NoError(t, err)
	assert.Contains(t, found, filepath.Join("sub", "b.md"), "a file in a subfolder is named by its path under the folder")
}

// Removing a folder source removes every file's memory with it.
func TestKnowledgeFolderRemoveDeletesEveryFile(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "docs")
	putFile(t, filepath.Join(dir, "a.md"), "alpha first")
	putFile(t, filepath.Join(dir, "b.md"), "alpha second")
	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.NoError(t, err)
	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)

	_, err = env.call(ctx, "knowledge", map[string]any{"action": "remove", "id": sourceID(t, listed, "folder: "+dir)})
	require.NoError(t, err)
	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.NotContains(t, found, "alpha", "no file of the removed folder is recalled")
}

// A repository in a merge conflict lists the conflicted file once per stage; the folder keeps it once.
func TestKnowledgeFolderInAMergeConflictKeepsEachFileOnce(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "repo")
	putFile(t, filepath.Join(dir, "a.md"), "alpha base\n")
	require.NoError(t, exec.Command("git", "init", "-q", dir).Run())
	gitIn(t, dir, "add", "a.md")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "checkout", "-q", "-b", "other")
	putFile(t, filepath.Join(dir, "a.md"), "alpha theirs\n")
	gitIn(t, dir, "commit", "-q", "-am", "theirs")
	gitIn(t, dir, "checkout", "-q", "-")
	putFile(t, filepath.Join(dir, "a.md"), "alpha ours\n")
	gitIn(t, dir, "commit", "-q", "-am", "ours")
	merge := exec.Command("git", "-C", dir, "-c", "commit.gpgsign=false", "merge", "-q", "other")
	_ = merge.Run() // a conflict is what this test needs; the exit status says it happened

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "repo"})
	require.NoError(t, err)
	assert.Contains(t, out, "1 files", "the conflicted file is one file of the folder")
}

// A tracked file deleted from the work tree is reported as missing, not as a link or a special file.
func TestKnowledgeFolderReportsDeletedTrackedFilesAsMissing(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "repo")
	putFile(t, filepath.Join(dir, "gone.md"), "alpha gone")
	putFile(t, filepath.Join(dir, "keep.md"), "alpha kept")
	require.NoError(t, exec.Command("git", "init", "-q", dir).Run())
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	require.NoError(t, os.Remove(filepath.Join(dir, "gone.md")))

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "repo"})
	require.NoError(t, err)
	assert.Contains(t, out, "1 files")
	assert.Contains(t, out, "1 tracked files missing from the folder left out")
	assert.NotContains(t, out, "links and special files")
}

// One file that cannot be read (a hard link, here) is skipped and reported; the rest of the folder is still kept.
func TestKnowledgeFolderSkipsAHardLinkedFileAndSaysSo(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "docs")
	putFile(t, filepath.Join(dir, "good.md"), "alpha good")
	outside := filepath.Join(t.TempDir(), "outside.md")
	putFile(t, outside, "alpha outside")
	require.NoError(t, os.Link(outside, filepath.Join(dir, "linked.md")))

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.NoError(t, err, "a hard-linked file does not fail the folder")
	assert.Contains(t, out, "1 files")
	assert.Contains(t, out, "1 files that could not be read left out")
}

// A subfolder that cannot be listed is reported as an unreadable folder, not as a link or a special file.
func TestKnowledgeFolderReportsAnUnreadableSubfolder(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "docs")
	putFile(t, filepath.Join(dir, "a.md"), "alpha top")
	locked := filepath.Join(dir, "locked")
	putFile(t, filepath.Join(locked, "hidden.md"), "alpha hidden")
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.NoError(t, err)
	assert.Contains(t, out, "1 folders that could not be read left out")
	assert.NotContains(t, out, "links and special files")
}

// A tracked folder that was replaced by a link to .git does not get the git internals ingested: the protection is judged on
// the resolved path, not on the name the folder has in the repository.
func TestKnowledgeFolderLinkedToGitIsNotIngested(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "repo")
	putFile(t, filepath.Join(dir, "keep.md"), "alpha kept")
	putFile(t, filepath.Join(dir, "cfg", "HEAD"), "ref: refs/heads/main\n")
	require.NoError(t, exec.Command("git", "init", "-q", dir).Run())
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	require.NoError(t, os.RemoveAll(filepath.Join(dir, "cfg")))
	require.NoError(t, os.Symlink(".git", filepath.Join(dir, "cfg")))

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "repo"})
	require.NoError(t, err)
	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha kept")
	assert.NotContains(t, found, "refs/heads", "a file reached through a link into .git is protected")
}

// Ingesting a folder with a context that is already cancelled stops reading and returns the cancellation.
func TestKnowledgeFolderStopsWhenItsContextIsCancelled(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	dir := filepath.Join(botDirectory(t, env), "docs")
	for i := 0; i < 5; i++ {
		putFile(t, filepath.Join(dir, fmt.Sprintf("f%d.env", i)), "alpha secret")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.Error(t, err)
	assert.True(t, errors.Is(err, context.Canceled), "the cancellation is reported, not a folder with no text: %v", err)
}

// A file with no text is left out and counted; it is not kept as an empty memory.
func TestKnowledgeFolderLeavesOutTheEmptyFiles(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "docs")
	putFile(t, filepath.Join(dir, "a.md"), "alpha kept")
	putFile(t, filepath.Join(dir, "blank.md"), "  \n\t\n")

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.NoError(t, err)
	assert.Contains(t, out, "1 files")
	assert.Contains(t, out, "1 empty files left out")
}
