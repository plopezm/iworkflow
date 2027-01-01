package contentsearch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// gitRun runs git in dir and fails the test when git fails. It never commits.
func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	//nolint:gosec // fixed git arguments and a temporary test directory
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, string(out))
}

// gitignoreFilePaths lists the paths of a result in the order the searcher returned them.
func gitignoreFilePaths(result models.ContentResult) []string {
	paths := make([]string, 0, len(result.Files))
	for _, file := range result.Files {
		paths = append(paths, file.Path)
	}
	return paths
}

// requireSearchersAgree runs every searcher on root and requires exactly the expected paths. The
// ripgrep run is the reference: a walker that disagrees with rg fails here too.
func requireSearchersAgree(t *testing.T, root string, text string, expected []string) {
	t.Helper()
	for name, searcher := range searchers(t) {
		t.Run(name, func(t *testing.T) {
			got, err := searcher.Search(context.Background(), root, query(t, text, false, false, false))
			require.NoError(t, err)
			require.Equal(t, expected, gitignoreFilePaths(got))
		})
	}
}

func TestSearchersHonourGitignoreInsideARepository(t *testing.T) {
	root := writeTree(t, map[string]string{
		".gitignore":     "secret.txt\nbuild/\n*.log\n",
		"a.txt":          "needle\n",
		".hidden.txt":    "needle\n",
		"secret.txt":     "needle\n",
		"build/o.txt":    "needle\n",
		"debug.log":      "needle\n",
		"sub/.gitignore": "local.txt\n",
		"sub/local.txt":  "needle\n",
		"sub/keep.txt":   "needle\n",
	})
	gitRun(t, root, "init", "-q", ".")
	// A tracked file that matches .gitignore stays out, as ripgrep leaves it out.
	gitRun(t, root, "add", "-f", "secret.txt")

	requireSearchersAgree(t, root, "needle", []string{".hidden.txt", "a.txt", "sub/keep.txt"})
}

func TestSearchersIgnoreGitignoreOutsideARepositoryLikeRipgrep(t *testing.T) {
	root := writeTree(t, map[string]string{
		".gitignore": "x.txt\n",
		"x.txt":      "needle\n",
		"y.txt":      "needle\n",
	})

	requireSearchersAgree(t, root, "needle", []string{"x.txt", "y.txt"})
}

func TestSearchersHonourTheGitignoreOfANestedRepository(t *testing.T) {
	root := writeTree(t, map[string]string{
		"top.txt":          "needle\n",
		"child/.gitignore": "skip.txt\n",
		"child/skip.txt":   "needle\n",
		"child/keep.txt":   "needle\n",
	})
	gitRun(t, filepath.Join(root, "child"), "init", "-q", ".")

	requireSearchersAgree(t, root, "needle", []string{"child/keep.txt", "top.txt"})
}

func TestWalkerNeverFollowsSymlinksInsideARepository(t *testing.T) {
	outside := writeTree(t, map[string]string{"secret.txt": "needle\n"})
	root := writeTree(t, map[string]string{"a.txt": "needle\n"})
	gitRun(t, root, "init", "-q", ".")
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")))

	requireSearchersAgree(t, root, "needle", []string{"a.txt"})
}

func TestWalkerKeepsSkippingNodeModulesInsideARepository(t *testing.T) {
	root := writeTree(t, map[string]string{
		"a.txt":                 "needle\n",
		"node_modules/pkg/x.js": "needle\n",
	})
	gitRun(t, root, "init", "-q", ".")

	got, err := NewWalkSearcher().Search(context.Background(), root, query(t, "needle", false, false, false))

	require.NoError(t, err)
	require.Equal(t, []string{"a.txt"}, gitignoreFilePaths(got))
}

// gitOutput runs git in dir and returns its trimmed output. It never commits.
func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	//nolint:gosec // fixed git arguments and a temporary test directory
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

func TestWalkerNeverReadsThroughASymlinkedFolderInsideARepository(t *testing.T) {
	outside := writeTree(t, map[string]string{"file.txt": "needle\n"})
	root := writeTree(t, map[string]string{"dir/file.txt": "needle\n", "a.txt": "needle\n"})
	gitRun(t, root, "init", "-q", ".")
	gitRun(t, root, "add", "dir/file.txt")
	// The index still lists dir/file.txt after the tracked folder became a link to outside the root.
	require.NoError(t, os.RemoveAll(filepath.Join(root, "dir")))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "dir")))

	requireSearchersAgree(t, root, "needle", []string{"a.txt"})
}

func TestWalkerSearchesAnInitializedSubmoduleLikeRipgrep(t *testing.T) {
	child := writeTree(t, map[string]string{
		".gitignore": "skip.txt\n",
		"skip.txt":   "needle\n",
		"keep.txt":   "needle\n",
	})
	gitRun(t, child, "init", "-q", ".")
	gitRun(t, child, "add", ".gitignore", "keep.txt")
	gitRun(t, child, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-q", "-m", "init")
	root := writeTree(t, map[string]string{"top.txt": "needle\n"})
	gitRun(t, root, "init", "-q", ".")
	gitRun(t, root, "-c", "protocol.file.allow=always", "submodule", "add", "-q", child, "sub")

	requireSearchersAgree(t, root, "needle", []string{"sub/keep.txt", "top.txt"})
}

func TestUninitializedSubmoduleYieldsNothing(t *testing.T) {
	root := writeTree(t, map[string]string{"top.txt": "needle\n"})
	gitRun(t, root, "init", "-q", ".")
	gitRun(t, root, "update-index", "--add", "--cacheinfo", "160000,0123456789abcdef0123456789abcdef01234567,sub")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "sub"), 0o750))

	requireSearchersAgree(t, root, "needle", []string{"top.txt"})
}

func TestUnmergedPathIsSearchedOnce(t *testing.T) {
	root := writeTree(t, map[string]string{"conf.txt": "needle\n", "a.txt": "needle\n"})
	gitRun(t, root, "init", "-q", ".")
	blob := gitOutput(t, root, "hash-object", "-w", "conf.txt")
	// Three index stages for one path: a merge conflict, which `git ls-files` lists once per stage.
	stages := ""
	for _, stage := range []string{"1", "2", "3"} {
		stages += "100644 " + blob + " " + stage + "\tconf.txt\n"
	}
	cmd := exec.Command("git", "-C", root, "update-index", "--index-info")
	cmd.Stdin = strings.NewReader(stages)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	requireSearchersAgree(t, root, "needle", []string{"a.txt", "conf.txt"})
}
