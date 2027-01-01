package symbols_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// newGitRepo creates a git repository with the given files staged (tracked).
func newGitRepo(t *testing.T, tracked map[string]string) string {
	t.Helper()
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	for name, content := range tracked {
		writeFile(t, root, name, content)
	}
	if len(tracked) > 0 {
		runGit(t, root, "add", "-A")
	}
	return root
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:noctx // test helper
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func writeFile(t *testing.T, root string, name string, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(name))
	require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(t, os.WriteFile(full, []byte(content), 0o600))
}

// describe renders a symbol as "name|kind|path|line" for compact comparisons.
func describe(symbol models.Symbol) string {
	return fmt.Sprintf("%s|%s|%s|%d", symbol.Name(), symbol.Kind(), symbol.Path(), symbol.Line())
}

func describeAll(symbols []models.Symbol) []string {
	out := make([]string, 0, len(symbols))
	for _, symbol := range symbols {
		out = append(out, describe(symbol))
	}
	return out
}

func mustQuery(t *testing.T, text string, limit int) models.SymbolQuery {
	t.Helper()
	query, err := models.NewSymbolQuery(text, limit)
	require.NoError(t, err)
	return query
}

// containsSymbol reports whether one of the described symbols equals want exactly.
func containsSymbol(described []string, want string) bool {
	for _, got := range described {
		if got == want {
			return true
		}
	}
	return false
}
