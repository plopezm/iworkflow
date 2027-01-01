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

// codegraphNodes is the JSON shape `codegraph query -j` prints (verified against codegraph 0.x).
const codegraphNodes string = `[
  {"node": {"kind": "struct", "name": "Greeter", "filePath": "pkg/g.go", "startLine": 4}, "score": 86},
  {"node": {"kind": "function", "name": "Escape", "filePath": "../outside.go", "startLine": 1}, "score": 20},
  {"node": {"kind": "method", "name": "HelloWorld", "filePath": "pkg/g.go", "startLine": 6}, "score": 10}
]`

// fakeCodegraph writes an executable named codegraph into a temp dir. Every invocation appends its
// argv to record as one bracketed line, then runs body (a POSIX sh snippet). Callers pass body with
// the sync/query cases already written.
func fakeCodegraph(t *testing.T, body string) (binary string, record string) {
	t.Helper()
	dir := t.TempDir()
	binary = filepath.Join(dir, "codegraph")
	record = filepath.Join(dir, "argv.log")
	script := "#!/bin/sh\nprintf '[%s]' \"$@\" >> '" + record + "'\nprintf '\\n' >> '" + record + "'\n" + body + "\n"
	require.NoError(t, os.WriteFile(binary, []byte(script), 0o700)) //nolint:gosec // test executable
	return binary, record
}

func writeFixture(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.json")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func readRecord(t *testing.T, record string) []string {
	t.Helper()
	data, err := os.ReadFile(record) //nolint:gosec // test record written by fakeCodegraph
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// indexedRoot is a directory that looks like a codegraph-indexed project.
func indexedRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, ".codegraph"), 0o755))
	return root
}

func TestCodegraphIsUsedWhenIndexExistsAndSkipsInvalidNodes(t *testing.T) {
	fixture := writeFixture(t, codegraphNodes)
	binary, record := fakeCodegraph(t, `case "$2" in sync) exit 0;; query) cat '`+fixture+`'; exit 0;; esac`)
	root := indexedRoot(t)
	searcher := symbols.NewSearcher(symbols.Config{CodegraphBinary: binary})

	found, err := searcher.Search(context.Background(), root, mustQuery(t, "Greeter", 20))
	require.NoError(t, err)
	require.Equal(t, []string{"Greeter|struct|pkg/g.go|4", "HelloWorld|method|pkg/g.go|6"}, describeAll(found))

	calls := readRecord(t, record)
	require.Len(t, calls, 2)
	require.Equal(t, "[--no-color][sync][-q]["+root+"]", calls[0])
	require.Equal(t, "[--no-color][query][-p]["+root+"][-j][-l][20][--][Greeter]", calls[1])
}

func TestCodegraphQueryStartingWithDashIsNeverAFlag(t *testing.T) {
	fixture := writeFixture(t, "[]")
	binary, record := fakeCodegraph(t, `case "$2" in sync) exit 0;; query) cat '`+fixture+`'; exit 0;; esac`)
	root := indexedRoot(t)
	searcher := symbols.NewSearcher(symbols.Config{CodegraphBinary: binary})

	_, err := searcher.Search(context.Background(), root, mustQuery(t, "--output=/tmp/x", 5))
	require.NoError(t, err)

	calls := readRecord(t, record)
	require.Equal(t, "[--no-color][query][-p]["+root+"][-j][-l][5][--][--output=/tmp/x]", calls[len(calls)-1])
}

func TestCodegraphIsNotInvokedWithoutIndex(t *testing.T) {
	binary, record := fakeCodegraph(t, `exit 0`)
	root := newGitRepo(t, map[string]string{"pkg/g.go": "package pkg\n\nfunc Greeter() {}\n"})
	searcher := symbols.NewSearcher(symbols.Config{CodegraphBinary: binary})

	found := searchLight(t, searcher, root, "Greeter")
	require.Contains(t, found, "Greeter|function|pkg/g.go|3")
	require.Empty(t, readRecord(t, record), "codegraph must not run without a .codegraph index")
}

func TestCodegraphMissingBinaryFallsBackToLightIndex(t *testing.T) {
	root := newGitRepo(t, map[string]string{"pkg/g.go": "package pkg\n\nfunc Greeter() {}\n"})
	indexed := indexedRoot(t)
	writeFile(t, indexed, "pkg/g.go", "package pkg\n\nfunc Greeter() {}\n")
	runGit(t, indexed, "init", "-q")
	runGit(t, indexed, "add", "-A")
	searcher := symbols.NewSearcher(symbols.Config{CodegraphBinary: filepath.Join(t.TempDir(), "absent-codegraph")})

	require.Contains(t, searchLight(t, searcher, root, "Greeter"), "Greeter|function|pkg/g.go|3")
	require.Contains(t, searchLight(t, searcher, indexed, "Greeter"), "Greeter|function|pkg/g.go|3")
}

func TestCodegraphQueryFailureFallsBackToLightIndex(t *testing.T) {
	binary, _ := fakeCodegraph(t, `case "$2" in sync) exit 0;; query) echo "✗ Search failed" ; exit 1;; esac`)
	root := indexedRoot(t)
	writeFile(t, root, "pkg/g.go", "package pkg\n\nfunc Greeter() {}\n")
	runGit(t, root, "init", "-q")
	runGit(t, root, "add", "-A")
	searcher := symbols.NewSearcher(symbols.Config{CodegraphBinary: binary})

	require.Contains(t, searchLight(t, searcher, root, "Greeter"), "Greeter|function|pkg/g.go|3")
}

func TestCodegraphSyncFailureSkipsQueryAndFallsBack(t *testing.T) {
	binary, record := fakeCodegraph(t, `case "$2" in sync) echo locked; exit 1;; query) echo '[]'; exit 0;; esac`)
	root := indexedRoot(t)
	writeFile(t, root, "pkg/g.go", "package pkg\n\nfunc Greeter() {}\n")
	runGit(t, root, "init", "-q")
	runGit(t, root, "add", "-A")
	searcher := symbols.NewSearcher(symbols.Config{CodegraphBinary: binary})

	require.Contains(t, searchLight(t, searcher, root, "Greeter"), "Greeter|function|pkg/g.go|3")
	calls := readRecord(t, record)
	require.Len(t, calls, 1, "a failed sync must not be followed by a query")
}

func TestCodegraphTimeoutFallsBackToLightIndex(t *testing.T) {
	binary, _ := fakeCodegraph(t, `case "$2" in sync) exit 0;; query) exec sleep 5;; esac`)
	root := indexedRoot(t)
	writeFile(t, root, "pkg/g.go", "package pkg\n\nfunc Greeter() {}\n")
	runGit(t, root, "init", "-q")
	runGit(t, root, "add", "-A")
	searcher := symbols.NewSearcher(symbols.Config{CodegraphBinary: binary, CodegraphQueryTimeout: 200 * time.Millisecond})

	started := time.Now()
	require.Contains(t, searchLight(t, searcher, root, "Greeter"), "Greeter|function|pkg/g.go|3")
	require.Less(t, time.Since(started), 3*time.Second)
}

func TestCodegraphOversizedOutputFallsBackToLightIndex(t *testing.T) {
	binary, _ := fakeCodegraph(t, `case "$2" in sync) exit 0;; query) head -c 2097152 /dev/zero; exit 0;; esac`)
	root := indexedRoot(t)
	writeFile(t, root, "pkg/g.go", "package pkg\n\nfunc Greeter() {}\n")
	runGit(t, root, "init", "-q")
	runGit(t, root, "add", "-A")
	searcher := symbols.NewSearcher(symbols.Config{CodegraphBinary: binary})

	require.Contains(t, searchLight(t, searcher, root, "Greeter"), "Greeter|function|pkg/g.go|3")
}

func TestCodegraphInvalidJSONFallsBackToLightIndex(t *testing.T) {
	binary, _ := fakeCodegraph(t, `case "$2" in sync) exit 0;; query) echo "not json"; exit 0;; esac`)
	root := indexedRoot(t)
	writeFile(t, root, "pkg/g.go", "package pkg\n\nfunc Greeter() {}\n")
	runGit(t, root, "init", "-q")
	runGit(t, root, "add", "-A")
	searcher := symbols.NewSearcher(symbols.Config{CodegraphBinary: binary})

	require.Contains(t, searchLight(t, searcher, root, "Greeter"), "Greeter|function|pkg/g.go|3")
}
