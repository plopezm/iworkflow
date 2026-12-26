package bots_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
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

// countingEmbedders embeds with the keyword embedder and counts the texts it embeds.
type countingEmbedders struct{ texts *int }

func (c countingEmbedders) For(context.Context, models.ModelRef) (outbound.Embedder, error) {
	return c, nil
}

func (c countingEmbedders) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	*c.texts += len(texts)
	return keywordEmbedder{}.Embed(ctx, texts)
}

// The source limit is checked before anything is embedded: a page the bot has no room for is refused with no embedding.
func TestKnowledgeAddIsRefusedAtTheSourceLimitBeforeEmbedding(t *testing.T) {
	srv := webServer(t, webText("alpha"))
	texts := 0
	env := buildKnowledgeEnvWith(t, countingEmbedders{texts: &texts}, allowServer(t, srv), nil, nil)
	ctx := context.Background()
	for i := 0; i < models.MaxKnowledgeSources; i++ {
		_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "text", "name": fmt.Sprintf("note %02d", i), "content": "alpha"})
		require.NoError(t, err)
	}
	before := texts

	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "url", "url": lanURL(srv.URL + "/extra")})
	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrKnowledgeLimit)
	assert.Equal(t, before, texts, "no text of the refused page is embedded")
}

// A page redirected after it was stored is replaced in place when it is added again at the limit, not refused.
func TestKnowledgeRedirectedPageReplacesItsSourceAtTheLimit(t *testing.T) {
	moved := false
	srv := webServer(t, func(w http.ResponseWriter, r *http.Request) {
		if moved && r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		webText("alpha "+strings.Trim(r.URL.Path, "/"))(w, r)
	})
	env := newKnowledgeEnv(t, allowServer(t, srv), nil)
	ctx := context.Background()
	add := map[string]any{"action": "add", "kind": "url", "url": lanURL(srv.URL + "/start")}
	_, err := env.call(ctx, "knowledge", add)
	require.NoError(t, err)
	for i := 1; i < models.MaxKnowledgeSources; i++ {
		_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "text", "name": fmt.Sprintf("note %02d", i), "content": "alpha"})
		require.NoError(t, err)
	}
	moved = true

	_, err = env.call(ctx, "knowledge", add)
	require.NoError(t, err, "a page the bot keeps is replaced at the limit")
	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(listed, "url: "), "the page is one source")
	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha final"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha final", "the source holds the text of the final page")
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

// Deleting a folder's own memory through the memory tool removes every file of the folder with it, as removing the source does.
func TestKnowledgeFolderMemoryDeleteRemovesEveryFile(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "docs")
	putFile(t, filepath.Join(dir, "a.md"), "alpha first")
	putFile(t, filepath.Join(dir, "b.md"), "alpha second")
	_, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.NoError(t, err)
	listed, err := env.call(ctx, "knowledge", map[string]any{"action": "list"})
	require.NoError(t, err)

	_, err = env.call(ctx, "memory", map[string]any{"action": "remove", "id": sourceID(t, listed, "folder: "+dir)})
	require.NoError(t, err)
	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.NotContains(t, found, "alpha", "no file memory of the removed folder is left")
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

// countingFailingEmbedders stands for an embeddings endpoint that is down, and counts the times it is asked for a vector.
type countingFailingEmbedders struct{ calls *int }

func (c countingFailingEmbedders) For(context.Context, models.ModelRef) (outbound.Embedder, error) {
	*c.calls++
	return nil, errors.New("embeddings endpoint down")
}

// A folder whose embeddings endpoint is down asks it once: after the first failure the rest of the folder is stored lexical-only,
// and the folder is still searchable by its words.
func TestKnowledgeFolderStopsEmbeddingAfterTheFirstEndpointFailure(t *testing.T) {
	calls := 0
	env := buildKnowledgeEnvWith(t, countingFailingEmbedders{calls: &calls}, tools.WebConfig{}, nil, nil)
	ctx := context.Background()
	dir := filepath.Join(botDirectory(t, env), "docs")
	putFile(t, filepath.Join(dir, "a.md"), "alpha first")
	putFile(t, filepath.Join(dir, "b.md"), "alpha second")
	putFile(t, filepath.Join(dir, "c.md"), "alpha third")

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.NoError(t, err, "a failing endpoint does not fail the folder")
	assert.Equal(t, 1, calls, "the endpoint is asked once for the folder, not once per file")
	assert.Contains(t, out, "keyword search only", "the result says the folder is searched by its words")

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha third"})
	require.NoError(t, err)
	assert.Contains(t, found, "c.md", "the last file is still searchable by its words")
}

// A bot directory inside a git repository ingests its folders. The repository above is not read, so the folder is listed as a folder
// of its own, and the result says so.
func TestKnowledgeFolderIngestWorksWhenTheBotDirectoryIsInsideARepository(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	bot := botDirectory(t, env)
	gitIn(t, filepath.Dir(bot), "init", "-q", ".")
	dir := filepath.Join(bot, "docs")
	putFile(t, filepath.Join(dir, "a.md"), "alpha inside")
	putFile(t, filepath.Join(bot, ".gitignore"), "local.cfg\n")
	putFile(t, filepath.Join(dir, "local.cfg"), "alpha ignored setting")

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "folder", "path": "docs"})
	require.NoError(t, err, "a folder inside a bot directory that is inside a repository is ingested")
	assert.Contains(t, out, "repository above", "the result says the repository above is not read")

	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha inside"})
	require.NoError(t, err)
	assert.Contains(t, found, "a.md", "the file of the folder is searchable")
	assert.NotContains(t, found, "ignored setting", "the .gitignore files inside the bot directory still apply")
}

// A file source longer than the file limit is cut to its first bytes, and the result says so.
func TestKnowledgeFileOverTheByteLimitIsCutAndSaysSo(t *testing.T) {
	env := newKnowledgeEnv(t, tools.WebConfig{}, nil)
	ctx := context.Background()
	putFile(t, filepath.Join(botDirectory(t, env), "big.md"), "alpha "+strings.Repeat("x", 70<<10))

	out, err := env.call(ctx, "knowledge", map[string]any{"action": "add", "kind": "file", "path": "big.md"})
	require.NoError(t, err)
	assert.Contains(t, out, "the file was cut: only the first 64 KiB were read", "the cut is said, not silent")
	found, err := env.call(ctx, "memory_search", map[string]any{"query": "alpha"})
	require.NoError(t, err)
	assert.Contains(t, found, "alpha", "the kept part is searchable")
}
