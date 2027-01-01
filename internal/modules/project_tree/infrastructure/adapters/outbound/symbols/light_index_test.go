package symbols_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/symbols"
)

// fakeClock is an injected clock so cache expiry is deterministic.
type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

func searchLight(t *testing.T, searcher *symbols.Searcher, root string, text string) []string {
	t.Helper()
	found, err := searcher.Search(context.Background(), root, mustQuery(t, text, 100))
	require.NoError(t, err)
	return describeAll(found)
}

func TestLightIndexExtractsSymbolsPerLanguage(t *testing.T) {
	root := newGitRepo(t, map[string]string{
		"pkg/g.go": "package pkg\n\n// Greeter greets.\ntype Greeter struct{}\n\n" +
			"func (g Greeter) HelloWorld() string { return \"hi\" }\n\nfunc NewGreeter() Greeter { return Greeter{} }\n",
		"web/card.templ": "package web\n\ntempl ProjectCard(name string) {\n\t<div>{ name }</div>\n}\n",
		"web/app.ts": "export function renderTree(x: number) {}\nexport class TreeView {}\n" +
			"export const mountPanel = (el) => el\ninterface TreeOptions {}\ntype Mode = string\n",
		"lib/worker.rs": "pub fn spawn_worker() {}\npub struct WorkerPool {}\nenum State { A }\ntrait Runner {}\n",
		"tools/tool.py": "class DiffTool:\n    def render_diff(self):\n        pass\n\nasync def fetch_data():\n    pass\n",
	})
	searcher := symbols.NewSearcher(symbols.Config{})

	tests := []struct {
		query string
		want  string
	}{
		{"Greeter", "Greeter|struct|pkg/g.go|4"},
		{"HelloWorld", "HelloWorld|method|pkg/g.go|6"},
		{"NewGreeter", "NewGreeter|function|pkg/g.go|8"},
		{"ProjectCard", "ProjectCard|template|web/card.templ|3"},
		{"renderTree", "renderTree|function|web/app.ts|1"},
		{"TreeView", "TreeView|class|web/app.ts|2"},
		{"mountPanel", "mountPanel|function|web/app.ts|3"},
		{"TreeOptions", "TreeOptions|interface|web/app.ts|4"},
		{"Mode", "Mode|type|web/app.ts|5"},
		{"spawn_worker", "spawn_worker|function|lib/worker.rs|1"},
		{"WorkerPool", "WorkerPool|struct|lib/worker.rs|2"},
		{"State", "State|enum|lib/worker.rs|3"},
		{"Runner", "Runner|trait|lib/worker.rs|4"},
		{"DiffTool", "DiffTool|class|tools/tool.py|1"},
		{"render_diff", "render_diff|method|tools/tool.py|2"},
		{"fetch_data", "fetch_data|function|tools/tool.py|5"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			described := searchLight(t, searcher, root, tt.query)
			require.True(t, containsSymbol(described, tt.want), "want %s in %v", tt.want, described)
		})
	}
}

func TestLightIndexSkipsBinaryOversizedUnsupportedAndSymlinks(t *testing.T) {
	huge := "func Huge() {}\n" + strings.Repeat("// padding\n", 60000)
	root := newGitRepo(t, map[string]string{
		"notes.txt": "func Hidden() {}\n",
		"bin.go":    "package x\x00\nfunc Binary() {}\n",
		"big.go":    huge,
		"pkg/g.go":  "package pkg\n\nfunc NewGreeter() {}\n",
	})
	require.NoError(t, os.Symlink(filepath.Join("pkg", "g.go"), filepath.Join(root, "linked.go")))
	runGit(t, root, "add", "-A")
	searcher := symbols.NewSearcher(symbols.Config{})

	require.Empty(t, searchLight(t, searcher, root, "Hidden"))
	require.Empty(t, searchLight(t, searcher, root, "Binary"))
	require.Empty(t, searchLight(t, searcher, root, "Huge"))
	for _, described := range searchLight(t, searcher, root, "NewGreeter") {
		require.NotContains(t, described, "linked.go")
	}
}

func TestLightIndexListsOnlyNonIgnoredFiles(t *testing.T) {
	root := newGitRepo(t, map[string]string{"tracked.go": "package x\n\nfunc Tracked() {}\n"})
	writeFile(t, root, ".gitignore", "ignored/\n")
	writeFile(t, root, "ignored/x.go", "package x\n\nfunc IgnoredThing() {}\n")
	writeFile(t, root, "new.go", "package x\n\nfunc FreshThing() {}\n")
	searcher := symbols.NewSearcher(symbols.Config{})

	require.NotEmpty(t, searchLight(t, searcher, root, "FreshThing"))
	require.Empty(t, searchLight(t, searcher, root, "IgnoredThing"))
}

func TestLightIndexReturnsNothingOutsideGit(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a.go", "package x\n\nfunc Loose() {}\n")
	searcher := symbols.NewSearcher(symbols.Config{})

	require.Empty(t, searchLight(t, searcher, root, "Loose"))
}

func TestLightIndexApproximateNameMatching(t *testing.T) {
	root := newGitRepo(t, map[string]string{"pkg/g.go": "package pkg\n\ntype Greeter struct{}\n\nfunc NewGreeter() {}\n"})
	searcher := symbols.NewSearcher(symbols.Config{})

	exact := searchLight(t, searcher, root, "Greeter")
	require.NotEmpty(t, exact)
	require.Equal(t, "Greeter|struct|pkg/g.go|3", exact[0], "exact name ranks first")

	require.True(t, containsSymbol(searchLight(t, searcher, root, "grtr"), "Greeter|struct|pkg/g.go|3"))
	require.True(t, containsSymbol(searchLight(t, searcher, root, "greter"), "Greeter|struct|pkg/g.go|3"))
}

// S5: the index is not re-listed on a timer. A search answers with the index it has, and a change reaches it only when the
// change is signalled and the debounce has passed.
func TestLightIndexServesItsIndexUntilAChangeIsSignalled(t *testing.T) {
	root := newGitRepo(t, map[string]string{"a.go": "package x\n\nfunc OldName() {}\n"})
	clock := &fakeClock{now: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)}
	searcher := symbols.NewSearcher(symbols.Config{Now: clock.Now, IndexDebounce: 20 * time.Millisecond})
	t.Cleanup(searcher.Close)

	require.NotEmpty(t, searchLight(t, searcher, root, "OldName"))

	writeFile(t, root, "a.go", "package x\n\nfunc NewName() {}\n")
	runGit(t, root, "add", "-A")

	clock.now = clock.now.Add(time.Hour)
	require.Empty(t, searchLight(t, searcher, root, "NewName"), "no change was signalled, so the index still answers with what it has")

	searcher.Changed(root)
	require.Eventually(t, func() bool { return len(searchLight(t, searcher, root, "NewName")) > 0 }, 5*time.Second, 10*time.Millisecond, "a signalled change is indexed after the debounce")
}

func TestLightIndexReportsAGitFailureAndDoesNotCacheIt(t *testing.T) {
	root := newGitRepo(t, map[string]string{"a.go": "package a\n\nfunc Target() {}\n"})
	index := filepath.Join(root, ".git", "index")
	good, err := os.ReadFile(index)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(index, []byte("corrupt"), 0o600))
	searcher := symbols.NewSearcher(symbols.Config{CodegraphBinary: "codegraph-not-installed"})

	_, err = searcher.Search(context.Background(), root, mustQuery(t, "Target", 10))
	require.Error(t, err)

	require.NoError(t, os.WriteFile(index, good, 0o600))
	require.NotEmpty(t, searchLight(t, searcher, root, "Target"))
}

// A tracked folder replaced by a link to a folder outside the root is never read: git still lists the tracked files under
// it, but their declarations are outside the root and must not be answered. The node serves this index over its worktree,
// so a link there would otherwise expose files of the node.
func TestLightIndexNeverReadsThroughALinkedFolder(t *testing.T) {
	root := newGitRepo(t, map[string]string{
		"dir/y.go": "package dir\n\nfunc InsideDir() {}\n",
	})
	runGit(t, root, "add", "-A")
	outside := t.TempDir()
	writeFile(t, outside, "y.go", "package out\n\nfunc OutsideSecret() {}\n")
	require.NoError(t, os.RemoveAll(filepath.Join(root, "dir")))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "dir")))
	searcher := symbols.NewSearcher(symbols.Config{})

	require.Empty(t, searchLight(t, searcher, root, "OutsideSecret"), "a declaration outside the root is never answered")
}

// PRESERVE: a tracked folder that is a real folder is still indexed.
func TestLightIndexStillIndexesARealFolder(t *testing.T) {
	root := newGitRepo(t, map[string]string{
		"dir/y.go": "package dir\n\nfunc InsideDir() {}\n",
	})
	runGit(t, root, "add", "-A")
	searcher := symbols.NewSearcher(symbols.Config{})

	require.NotEmpty(t, searchLight(t, searcher, root, "InsideDir"))
}
