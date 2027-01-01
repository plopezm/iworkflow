package projecttree_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/infrastructure/adapters/outbound/symbols"
	"iworkflow/internal/modules/project_tree/infrastructure/di"
)

// sxGit runs git in dir and fails the test with its output when git fails.
func sxGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput() //nolint:noctx // test helper
	require.NoError(t, err, string(out))
}

// sxRepo makes a repository with the given files committed on its main branch.
func sxRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	sxGit(t, root, "init", "-q")
	for name, content := range files {
		sxWrite(t, root, name, content)
	}
	sxGit(t, root, "add", "-A")
	sxGit(t, root, "commit", "-qm", "init")
	return root
}

func sxWrite(t *testing.T, root string, name string, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(t, os.WriteFile(full, []byte(content), 0o600))
}

// sxSearch returns the "name|kind|path|line" of every declaration of root whose name matches text.
func sxSearch(t *testing.T, searcher *symbols.Searcher, root string, text string) []string {
	t.Helper()
	query, err := models.NewSymbolQuery(text, 100)
	require.NoError(t, err)
	found, err := searcher.Search(context.Background(), root, query)
	require.NoError(t, err)
	out := make([]string, 0, len(found))
	for _, symbol := range found {
		out = append(out, fmt.Sprintf("%s|%s|%s|%d", symbol.Name(), symbol.Kind(), symbol.Path(), symbol.Line()))
	}
	return out
}

func sxIndexFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".idx") {
			names = append(names, entry.Name())
		}
	}
	return names
}

// sxConfig is the configuration of the tests: a short debounce and idle time, and a data folder of their own.
func sxConfig(dir string) symbols.Config {
	return symbols.Config{IndexDir: dir, IndexDebounce: 50 * time.Millisecond, IndexIdle: time.Hour, IndexWorkers: 2}
}

// --- Languages: Java and Dart declarations are found through the searcher, as the other languages are.

func TestSymbolIndexFindsJavaAndDartDeclarations(t *testing.T) {
	root := sxRepo(t, map[string]string{
		"src/TreeView.java": "package demo;\n\npublic class TreeView {\n    public static void renderTree() {\n    }\n}\n",
		"lib/tree.dart":     "class DartTree {\n  Widget build() {\n    return null;\n  }\n}\n",
	})
	searcher := symbols.NewSearcher(sxConfig(t.TempDir()))
	t.Cleanup(searcher.Close)

	require.Contains(t, sxSearch(t, searcher, root, "TreeView"), "TreeView|class|src/TreeView.java|3")
	require.Contains(t, sxSearch(t, searcher, root, "renderTree"), "renderTree|method|src/TreeView.java|4")
	require.Contains(t, sxSearch(t, searcher, root, "DartTree"), "DartTree|class|lib/tree.dart|1")
	require.Contains(t, sxSearch(t, searcher, root, "build"), "build|method|lib/tree.dart|2")
}

// --- S3: the index is kept under the data folder, one binary file per workspace, and reused after a restart.

func TestSymbolIndexIsWrittenToTheIndexFolder(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Stored() {}\n"})
	dir := t.TempDir()
	searcher := symbols.NewSearcher(sxConfig(dir))
	t.Cleanup(searcher.Close)

	require.NotEmpty(t, sxSearch(t, searcher, root, "Stored"))

	files := sxIndexFiles(t, dir)
	require.Len(t, files, 1, "one binary index file per workspace")
	info, err := os.Stat(filepath.Join(dir, files[0]))
	require.NoError(t, err)
	require.NotZero(t, info.Size())
}

// A restart answers from the file at once; the changes made while the app was closed arrive with the background refresh.
func TestSymbolIndexIsLoadedFromItsFileAfterARestart(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc BeforeRestart() {}\n"})
	dir := t.TempDir()
	first := symbols.NewSearcher(sxConfig(dir))
	require.NotEmpty(t, sxSearch(t, first, root, "BeforeRestart"))
	first.Close()

	require.NoError(t, os.Remove(filepath.Join(root, "a.go")))
	sxGit(t, root, "add", "-A")

	second := symbols.NewSearcher(sxConfig(dir))
	t.Cleanup(second.Close)
	require.Contains(t, sxSearch(t, second, root, "BeforeRestart"), "BeforeRestart|function|a.go|3", "answered from the file before any refresh")
	require.Eventually(t, func() bool {
		return len(sxSearch(t, second, root, "BeforeRestart")) == 0
	}, 5*time.Second, 20*time.Millisecond, "the background refresh drops the deleted file")
}

// S3: a corrupt or old-format file is discarded and rebuilt from git.
func TestSymbolIndexDiscardsACorruptFileAndRebuildsIt(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Rebuilt() {}\n"})
	dir := t.TempDir()
	first := symbols.NewSearcher(sxConfig(dir))
	require.NotEmpty(t, sxSearch(t, first, root, "Rebuilt"))
	first.Close()

	files := sxIndexFiles(t, dir)
	require.Len(t, files, 1)
	garbage := []byte("not an index of any format")
	require.NoError(t, os.WriteFile(filepath.Join(dir, files[0]), garbage, 0o600))

	second := symbols.NewSearcher(sxConfig(dir))
	t.Cleanup(second.Close)
	require.Contains(t, sxSearch(t, second, root, "Rebuilt"), "Rebuilt|function|a.go|3")
	rewritten, err := os.ReadFile(filepath.Join(dir, files[0]))
	require.NoError(t, err)
	require.NotEqual(t, garbage, rewritten, "the corrupt file is replaced")
}

// S3: files are keyed by their content; identical content in two paths keeps each path apart.
func TestSymbolIndexKeepsIdenticalContentApartByPath(t *testing.T) {
	root := sxRepo(t, map[string]string{
		"one/a.go": "package one\n\nfunc SameBody() {}\n",
		"two/b.go": "package one\n\nfunc SameBody() {}\n",
	})
	searcher := symbols.NewSearcher(sxConfig(t.TempDir()))
	t.Cleanup(searcher.Close)

	found := sxSearch(t, searcher, root, "SameBody")
	require.ElementsMatch(t, []string{"SameBody|function|one/a.go|3", "SameBody|function|two/b.go|3"}, found)
}

// S3: each task worktree only records what differs from the workspace, and its own searches see its own changes.
func TestWorktreeSearchSeesItsOwnChangesOnly(t *testing.T) {
	root := sxRepo(t, map[string]string{"main.go": "package x\n\nfunc Shared() {}\n", "keep.go": "package x\n\nfunc Kept() {}\n"})
	worktree := filepath.Join(t.TempDir(), "task")
	sxGit(t, root, "worktree", "add", "-q", "-b", "task", worktree)
	sxWrite(t, worktree, "main.go", "package x\n\nfunc WorktreeOnly() {}\n")
	sxWrite(t, worktree, "fresh.go", "package x\n\nfunc Untracked() {}\n")
	require.NoError(t, os.Remove(filepath.Join(worktree, "keep.go")))

	searcher := symbols.NewSearcher(sxConfig(t.TempDir()))
	t.Cleanup(searcher.Close)

	require.Contains(t, sxSearch(t, searcher, root, "Shared"), "Shared|function|main.go|3")
	require.Empty(t, sxSearch(t, searcher, root, "WorktreeOnly"))

	require.Contains(t, sxSearch(t, searcher, worktree, "WorktreeOnly"), "WorktreeOnly|function|main.go|3")
	require.Contains(t, sxSearch(t, searcher, worktree, "Untracked"), "Untracked|function|fresh.go|3")
	require.Empty(t, sxSearch(t, searcher, worktree, "Shared"), "the worktree overwrote main.go")
	require.Empty(t, sxSearch(t, searcher, worktree, "Kept"), "the worktree deleted keep.go")
	require.Contains(t, sxSearch(t, searcher, root, "Kept"), "Kept|function|keep.go|3", "the workspace still has it")
}

// S3: modified and untracked files are hashed from their content, so their declarations are found.
func TestDirtyAndUntrackedFilesAreIndexedFromTheirContent(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Committed() {}\n"})
	sxWrite(t, root, "a.go", "package x\n\nfunc EditedNotStaged() {}\n")
	sxWrite(t, root, "new.go", "package x\n\nfunc NewUntracked() {}\n")
	searcher := symbols.NewSearcher(sxConfig(t.TempDir()))
	t.Cleanup(searcher.Close)

	require.Empty(t, sxSearch(t, searcher, root, "Committed"))
	require.Contains(t, sxSearch(t, searcher, root, "EditedNotStaged"), "EditedNotStaged|function|a.go|3")
	require.Contains(t, sxSearch(t, searcher, root, "NewUntracked"), "NewUntracked|function|new.go|3")
}

// S5: the index answers with what it has until a change is signalled, then refreshes after the debounce.
func TestSymbolIndexRefreshesOnlyWhenAChangeIsSignalled(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc OldName() {}\n"})
	searcher := symbols.NewSearcher(sxConfig(t.TempDir()))
	t.Cleanup(searcher.Close)
	require.NotEmpty(t, sxSearch(t, searcher, root, "OldName"))

	sxWrite(t, root, "a.go", "package x\n\nfunc NewName() {}\n")
	require.Empty(t, sxSearch(t, searcher, root, "NewName"), "no change was signalled, so the index still answers with what it has")

	searcher.Changed(root)
	require.Eventually(t, func() bool {
		return len(sxSearch(t, searcher, root, "NewName")) == 1
	}, 5*time.Second, 20*time.Millisecond)
}

// S5: a burst of changes of one worktree is coalesced into one refresh.
func TestSymbolIndexCoalescesBurstsOfChanges(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Burst() {}\n"})
	searcher := symbols.NewSearcher(symbols.Config{IndexDir: t.TempDir(), IndexDebounce: 150 * time.Millisecond, IndexIdle: time.Hour})
	t.Cleanup(searcher.Close)
	require.NotEmpty(t, sxSearch(t, searcher, root, "Burst"))
	before := searcher.Status(root).Refreshes

	for range 5 {
		searcher.Changed(root)
		time.Sleep(10 * time.Millisecond)
	}

	require.Eventually(t, func() bool { return searcher.Status(root).Refreshes == before+1 }, 5*time.Second, 10*time.Millisecond)
	require.Never(t, func() bool { return searcher.Status(root).Refreshes > before+1 }, 400*time.Millisecond, 20*time.Millisecond, "the burst made one refresh")
}

// S4: an index unused for the idle time leaves memory, and its file stays on disk.
func TestIdleIndexIsReleasedAndItsFileKept(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Idle() {}\n"})
	dir := t.TempDir()
	searcher := symbols.NewSearcher(symbols.Config{IndexDir: dir, IndexDebounce: 10 * time.Millisecond, IndexIdle: 100 * time.Millisecond})
	t.Cleanup(searcher.Close)
	require.NotEmpty(t, sxSearch(t, searcher, root, "Idle"))

	require.Eventually(t, func() bool { return !searcher.Status(root).Loaded }, 5*time.Second, 20*time.Millisecond)
	require.Len(t, sxIndexFiles(t, dir), 1, "the file is kept")
	require.Contains(t, sxSearch(t, searcher, root, "Idle"), "Idle|function|a.go|3", "it is loaded again on the next use")
}

// S4: a workspace without tasks releases its index, and its file is kept.
func TestReleaseDropsTheIndexFromMemoryAndKeepsItsFile(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Released() {}\n"})
	dir := t.TempDir()
	searcher := symbols.NewSearcher(sxConfig(dir))
	t.Cleanup(searcher.Close)
	require.NotEmpty(t, sxSearch(t, searcher, root, "Released"))
	require.True(t, searcher.Status(root).Loaded)

	searcher.Release(root)

	require.Eventually(t, func() bool { return !searcher.Status(root).Loaded }, 5*time.Second, 10*time.Millisecond)
	require.Len(t, sxIndexFiles(t, dir), 1)
}

// S4: deleting a workspace deletes its index file.
func TestForgetDeletesTheIndexFile(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Forgotten() {}\n"})
	dir := t.TempDir()
	searcher := symbols.NewSearcher(sxConfig(dir))
	t.Cleanup(searcher.Close)
	require.NotEmpty(t, sxSearch(t, searcher, root, "Forgotten"))
	require.Len(t, sxIndexFiles(t, dir), 1, "the index was written before it is forgotten")

	searcher.Forget(root)

	require.Eventually(t, func() bool { return len(sxIndexFiles(t, dir)) == 0 }, 5*time.Second, 10*time.Millisecond)
	require.False(t, searcher.Status(root).Loaded)
}

// S4: at most two indexing workers run at once.
func TestBackgroundRefreshesRunAtMostTwoAtATime(t *testing.T) {
	searcher := symbols.NewSearcher(symbols.Config{IndexDir: t.TempDir(), IndexDebounce: 10 * time.Millisecond, IndexIdle: time.Hour, IndexWorkers: 2})
	t.Cleanup(searcher.Close)
	var roots []string
	for range 4 {
		root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Worker() {}\n"})
		roots = append(roots, root)
		require.NotEmpty(t, sxSearch(t, searcher, root, "Worker"))
	}

	for _, root := range roots {
		searcher.Changed(root)
	}

	require.Eventually(t, func() bool {
		for _, root := range roots {
			if searcher.Status(root).Refreshes < 2 {
				return false
			}
		}
		return true
	}, 10*time.Second, 10*time.Millisecond)
	require.LessOrEqual(t, searcher.Stats().PeakRunning, 2)
	require.Equal(t, 2, searcher.Stats().PeakRunning, "two workers run when four workspaces change")
}

// S5: saving a project file of a workspace signals its index, through the module's use case.
func TestSavingAProjectFileSignalsItsIndex(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Saved() {}\n"})
	workspaceID := uuid.New()
	module := di.NewModule(di.Deps{
		Workspaces: mapLookup{workspaceID: {Name: "ws", Path: root}},
		Symbols:    sxConfig(t.TempDir()),
	})
	t.Cleanup(module.CloseSymbols)

	require.NotEmpty(t, sxSearch(t, module.Symbols(), root, "Saved"), "a search builds the index; a save only refreshes it")
	require.NoError(t, module.WriteFile.Execute(context.Background(), models.WorkspaceScope(workspaceID), "a.go", "package x\n\nfunc SavedAgain() {}\n", models.FileVersion("package x\n\nfunc Saved() {}\n"), ""))

	require.Eventually(t, func() bool { return module.Symbols().Status(root).Refreshes == 2 }, 5*time.Second, 10*time.Millisecond)
	require.Contains(t, sxSearch(t, module.Symbols(), root, "SavedAgain"), "SavedAgain|function|a.go|3")
}

// PRESERVE: searches keep the ranking, the limit and the refusal of a relative root.
func TestSymbolIndexKeepsRankingLimitAndRelativeRootRefusal(t *testing.T) {
	root := sxRepo(t, map[string]string{"pkg/g.go": "package pkg\n\ntype Greeter struct{}\n\nfunc NewGreeter() {}\n"})
	searcher := symbols.NewSearcher(sxConfig(t.TempDir()))
	t.Cleanup(searcher.Close)

	found := sxSearch(t, searcher, root, "Greeter")
	require.Equal(t, "Greeter|struct|pkg/g.go|3", found[0], "exact name ranks first")
	require.Len(t, sxSearch(t, searcher, root, "Greeter"), 2)

	query, err := models.NewSymbolQuery("Greeter", 1)
	require.NoError(t, err)
	limited, err := searcher.Search(context.Background(), root, query)
	require.NoError(t, err)
	require.Len(t, limited, 1)

	_, err = searcher.Search(context.Background(), "relative", query)
	require.Error(t, err)
}

// A save the editor loses to a change on disk is refused and changes nothing, so it does not signal the index either.
func TestRefusedSaveDoesNotSignalItsIndex(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc OnDisk() {}\n"})
	workspaceID := uuid.New()
	module := di.NewModule(di.Deps{
		Workspaces: mapLookup{workspaceID: {Name: "ws", Path: root}},
		Symbols:    sxConfig(t.TempDir()),
	})
	t.Cleanup(module.CloseSymbols)

	err := module.WriteFile.Execute(context.Background(), models.WorkspaceScope(workspaceID), "a.go", "package x\n\nfunc Stale() {}\n", models.FileVersion("package x\n\nfunc Loaded() {}\n"), "")

	require.Error(t, err)
	require.Never(t, func() bool { return module.Symbols().Status(root).Refreshes > 0 }, 300*time.Millisecond, 10*time.Millisecond)
}

// Defect 1: a node (IndexMaxAge) notices changes that nothing signals once its last refresh is older than the bound.
func TestIndexWithAMaxAgeNoticesChangesWithoutASignal(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Old() {}\n"})
	var nowNanos atomic.Int64
	nowNanos.Store(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC).UnixNano())
	clock := func() time.Time { return time.Unix(0, nowNanos.Load()) }
	searcher := symbols.NewSearcher(symbols.Config{IndexDir: t.TempDir(), IndexDebounce: 20 * time.Millisecond, IndexIdle: time.Hour, IndexMaxAge: time.Minute, Now: clock})
	t.Cleanup(searcher.Close)
	require.NotEmpty(t, sxSearch(t, searcher, root, "Old"))

	sxWrite(t, root, "a.go", "package x\n\nfunc Fresh() {}\n")
	nowNanos.Add(int64(2 * time.Minute))

	require.Eventually(t, func() bool { return len(sxSearch(t, searcher, root, "Fresh")) == 1 }, 5*time.Second, 20*time.Millisecond)
}

// Defect 2: after a load every root is refreshed on its first use, not only the root that caused the load.
func TestEveryRootIsRefreshedOnItsFirstUseAfterALoad(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Before() {}\n"})
	worktree := filepath.Join(t.TempDir(), "task")
	sxGit(t, root, "worktree", "add", "-q", "-b", "task", worktree)
	dir := t.TempDir()
	first := symbols.NewSearcher(sxConfig(dir))
	require.NotEmpty(t, sxSearch(t, first, root, "Before"))
	require.NotEmpty(t, sxSearch(t, first, worktree, "Before"))
	first.Close()
	sxWrite(t, root, "a.go", "package x\n\nfunc After() {}\n")

	second := symbols.NewSearcher(sxConfig(dir))
	t.Cleanup(second.Close)
	require.NotEmpty(t, sxSearch(t, second, worktree, "Before"), "the first use after the load is the worktree")
	require.Eventually(t, func() bool { return len(sxSearch(t, second, root, "After")) == 1 }, 5*time.Second, 20*time.Millisecond)
}

// Defect 3: one unreadable file is left out; the rest of the workspace is still indexed.
func TestUnreadableFileIsLeftOutAndTheRestIsIndexed(t *testing.T) {
	root := sxRepo(t, map[string]string{"good.go": "package x\n\nfunc Readable() {}\n", "bad.go": "package x\n\nfunc Hidden() {}\n"})
	require.NoError(t, os.Chmod(filepath.Join(root, "bad.go"), 0o000))
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "bad.go"), 0o600) })
	searcher := symbols.NewSearcher(sxConfig(t.TempDir()))
	t.Cleanup(searcher.Close)

	require.Contains(t, sxSearch(t, searcher, root, "Readable"), "Readable|function|good.go|3")
	require.Empty(t, sxSearch(t, searcher, root, "Hidden"))
}

// Defect 4: a root that is a subfolder of a repository indexes its own files, with paths relative to it.
func TestSubfolderRootIndexesItsOwnFiles(t *testing.T) {
	repo := sxRepo(t, map[string]string{"sub/a.go": "package x\n\nfunc InSub() {}\n", "top.go": "package x\n\nfunc Top() {}\n"})
	searcher := symbols.NewSearcher(sxConfig(t.TempDir()))
	t.Cleanup(searcher.Close)

	require.Contains(t, sxSearch(t, searcher, filepath.Join(repo, "sub"), "InSub"), "InSub|function|a.go|3")
	require.Empty(t, sxSearch(t, searcher, filepath.Join(repo, "sub"), "Top"))
}

// S3: a save in a workspace without tasks never creates its index file.
func TestSavingInAWorkspaceWithoutTasksWritesNoIndex(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Plain() {}\n"})
	workspaceID := uuid.New()
	dir := t.TempDir()
	module := di.NewModule(di.Deps{Workspaces: mapLookup{workspaceID: {Name: "ws", Path: root}}, Symbols: sxConfig(dir)})
	t.Cleanup(module.CloseSymbols)

	require.NoError(t, module.WriteFile.Execute(context.Background(), models.WorkspaceScope(workspaceID), "a.go", "package x\n\nfunc Edited() {}\n", models.FileVersion("package x\n\nfunc Plain() {}\n"), ""))

	require.Never(t, func() bool { return len(sxIndexFiles(t, dir)) > 0 || module.Symbols().Status(root).Loaded }, 300*time.Millisecond, 10*time.Millisecond)
}

// S4/item 5: a prewarm of a never-indexed root builds its index in background and writes its file.
func TestPrewarmBuildsTheIndexInBackground(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Warm() {}\n"})
	dir := t.TempDir()
	searcher := symbols.NewSearcher(sxConfig(dir))
	t.Cleanup(searcher.Close)

	searcher.Prewarm(root)

	require.Eventually(t, func() bool { return searcher.Status(root).Refreshes == 1 && len(sxIndexFiles(t, dir)) == 1 }, 5*time.Second, 10*time.Millisecond)
	require.Contains(t, sxSearch(t, searcher, root, "Warm"), "Warm|function|a.go|3")
}

// S4/item 4: Loaded lists the workspaces whose index is in memory, so a removed task can find them.
func TestLoadedListsTheWorkspacesWithAnIndexInMemory(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Loaded() {}\n"})
	searcher := symbols.NewSearcher(sxConfig(t.TempDir()))
	t.Cleanup(searcher.Close)
	require.Empty(t, searcher.Loaded())

	require.NotEmpty(t, sxSearch(t, searcher, root, "Loaded"))
	require.Equal(t, []string{root}, searcher.Loaded())

	searcher.Release(root)
	require.Eventually(t, func() bool { return len(searcher.Loaded()) == 0 }, 5*time.Second, 10*time.Millisecond)
}

// Loaded names the main checkout even when a task worktree created the index, so the workspace of a removed task is found.
func TestLoadedNamesTheMainCheckoutWhenAWorktreeCreatedTheIndex(t *testing.T) {
	root := sxRepo(t, map[string]string{"a.go": "package x\n\nfunc Main() {}\n"})
	worktree := filepath.Join(t.TempDir(), "task")
	sxGit(t, root, "worktree", "add", "-q", "-b", "task", worktree)
	searcher := symbols.NewSearcher(sxConfig(t.TempDir()))
	t.Cleanup(searcher.Close)

	require.NotEmpty(t, sxSearch(t, searcher, worktree, "Main"))
	mainRoot, err := filepath.EvalSymlinks(root)
	require.NoError(t, err)
	require.Equal(t, []string{mainRoot}, searcher.Loaded())
}
