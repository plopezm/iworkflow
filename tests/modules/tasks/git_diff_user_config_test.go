package tasks_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
)

// userDiffConfig is configuration that changes what a plain git diff prints: colours, an external diff, a textconv
// filter, renames off and the prefix options. It is set in the test repository only, never in the global configuration.
var userDiffConfig = [][2]string{
	{"color.ui", "always"},
	{"color.diff", "always"},
	{"diff.external", "echo EXTERNAL-DIFF"},
	{"diff.renames", "false"},
	{"diff.noprefix", "true"},
	{"diff.mnemonicprefix", "true"},
	{"diff.suppressBlankEmpty", "true"},
	{"diff.submodule", "log"},
	{"diff.shout.textconv", "tr a-z A-Z"},
}

// newRenameFixture is a repository whose main holds notes/old-name.txt, with a task worktree on taskBranch.
func newRenameFixture(t *testing.T) worktreeFixture {
	t.Helper()
	repo := newGitRepository(t)
	require.NoError(t, os.MkdirAll(filepath.Join(repo, "notes"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(repo, "notes", "old-name.txt"), []byte("hola\n"), 0o644))
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-q", "-m", "pi: old name")
	adapter, root := newAdapter(t)
	worktree := adapter.WorktreePath("demo", "1234-feature")
	require.NoError(t, adapter.Create(bg(), repo, "main", taskBranch, worktree))
	return worktreeFixture{repo: repo, root: root, worktree: worktree, adapter: adapter}
}

// assertPlainDiff checks what a user's git configuration must not change: no colour codes, the plain header of every file,
// the rename as a rename, and the contents shown as git writes them, not through the external or textconv filter.
func assertPlainDiff(t *testing.T, label string, diff models.TaskDiff) {
	t.Helper()
	assert.NotContains(t, diff.Patch, "\x1b[", "%s: no colour codes in the patch", label)
	assert.NotContains(t, diff.Stat, "\x1b[", "%s: no colour codes in the stat", label)
	for _, commit := range diff.Commits {
		assert.NotContains(t, commit, "\x1b[", "%s: no colour codes in the log", label)
	}
	assert.NotContains(t, diff.Patch, "EXTERNAL-DIFF", "%s: the external diff does not run", label)
	assert.NotContains(t, diff.Patch, "HOLA", "%s: the textconv filter does not run", label)
	assert.NotContains(t, diff.Patch, "ACENTO", "%s: the textconv filter does not run", label)
	assert.Contains(t, diff.Patch, "+acento", "%s: the contents are shown as written", label)
	for _, line := range strings.Split(diff.Patch, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			assert.True(t, strings.HasPrefix(line, "diff --git a/"), "%s: plain header, got %q", label, line)
		}
	}
	assert.Contains(t, diff.Patch, "diff --git a/notes/old-name.txt b/notes/new-name.txt", "%s: the rename is one file", label)
	assert.Contains(t, diff.Patch, "rename from notes/old-name.txt", "%s: rename from", label)
	assert.Contains(t, diff.Patch, "rename to notes/new-name.txt", "%s: rename to", label)
	assert.Contains(t, diff.Stat, "=>", "%s: the stat shows the rename", label)
	assert.Contains(t, diff.Patch, "diff --git a/café.txt b/café.txt", "%s: a non-ASCII path is not quoted", label)
}

// The diffs of a worktree read the same whatever the user's git configuration says: plain headers, renames, and the
// new files too, which git compares through diff --no-index.
func TestDiffsAreFixedFormatWhateverTheUserConfigSays(t *testing.T) {
	f := newRenameFixture(t)
	gitCmd(t, f.worktree, "mv", "notes/old-name.txt", "notes/new-name.txt")
	gitCmd(t, f.worktree, "commit", "-q", "-m", "pi: rename")
	f.commitFile(t, "café.txt", "acento\n", "pi: accents")
	for _, kv := range userDiffConfig {
		gitCmd(t, f.repo, "config", kv[0], kv[1])
	}
	require.NoError(t, os.WriteFile(filepath.Join(f.worktree, "fresh.txt"), []byte("hola\n"), 0o644))

	committed, err := f.adapter.DiffCommitted(bg(), f.worktree, "main")
	require.NoError(t, err)
	assertPlainDiff(t, "committed", committed)
	assert.NotContains(t, committed.Patch, "fresh.txt", "the committed diff leaves out the new file")

	live, err := f.adapter.DiffLive(bg(), f.worktree, "main")
	require.NoError(t, err)
	assertPlainDiff(t, "live", live)
	assert.Contains(t, live.Patch, "diff --git a/fresh.txt b/fresh.txt", "the new file is plain too")
	assert.Contains(t, live.Patch, "+++ b/fresh.txt")
}

// A blank context line keeps its leading space whatever diff.suppressBlankEmpty says: the bot's review tells the lines of a
// file by their first character.
func TestDiffKeepsTheSpaceOfBlankContextLines(t *testing.T) {
	repo := newGitRepository(t)
	require.NoError(t, os.WriteFile(filepath.Join(repo, "blank.txt"), []byte("a\n\nb\n"), 0o644))
	gitCmd(t, repo, "add", ".")
	gitCmd(t, repo, "commit", "-q", "-m", "pi: blank")
	adapter, _ := newAdapter(t)
	worktree := adapter.WorktreePath("demo", "1234-feature")
	require.NoError(t, adapter.Create(bg(), repo, "main", taskBranch, worktree))
	gitCmd(t, repo, "config", "diff.suppressBlankEmpty", "true")
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "blank.txt"), []byte("a\n\nc\n"), 0o644))

	diff, err := adapter.DiffLive(bg(), worktree, "main")

	require.NoError(t, err)
	assert.Contains(t, diff.Patch, "\n a\n \n-b")
}
