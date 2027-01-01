package symbols

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// Bounds of the symbol index, so a huge repository cannot exhaust memory or time.
const (
	// maxIndexedFiles is the number of supported-language files read per refresh of one root.
	maxIndexedFiles int = 20000
	// maxIndexedFileBytes skips generated or minified files larger than this.
	maxIndexedFileBytes int64 = 512 << 10
	// maxIndexedSymbols caps the symbols answered per root.
	maxIndexedSymbols int = 200000
)

// gitListedFiles lists tracked and untracked files that git does not ignore, as `/`-separated paths. A root that is not a
// git repository has no files.
func gitListedFiles(ctx context.Context, root string) ([]string, error) {
	//nolint:gosec // argv only: root is an absolute project path and no value goes through a shell.
	cmd := exec.CommandContext(ctx, "git", "-C", root, "-c", "core.fsmonitor=false", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	// The untranslated message is how "not a repository" is told apart from a repository git cannot list.
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("list files: %w", ctxErr)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && bytes.Contains(exitErr.Stderr, []byte("not a git repository")) {
			return nil, nil
		}
		return nil, fmt.Errorf("list files with git: %w", err)
	}
	return parseGitFiles(out), nil
}

// parseGitFiles splits `git ls-files -z` output and keeps only plain relative paths (pure).
func parseGitFiles(out []byte) []string {
	var files []string
	for _, name := range strings.Split(string(out), "\x00") {
		if name == "" || models.ValidateRelative(name) != nil {
			continue
		}
		files = append(files, name)
	}
	return files
}

// readIndexable returns the content of a regular, bounded, non-binary file under root. realRoot is root with its symbolic
// links resolved. Links are skipped, and so is any file whose folder, once its links are resolved, lies outside realRoot: git
// still lists the tracked files under a folder that was replaced by a link, so the folders are checked as well as the file.
func readIndexable(root string, realRoot string, relative string) ([]byte, bool) {
	full, _, ok := containedRegular(root, realRoot, relative)
	if !ok {
		return nil, false
	}
	//nolint:gosec // full is a git-listed, relative, non-symlink file under root, checked above.
	content, err := os.ReadFile(full)
	if err != nil || int64(len(content)) > maxIndexedFileBytes || bytes.IndexByte(content, 0) >= 0 {
		return nil, false
	}
	return content, true
}

// containedRegular checks a listed file without reading it: its folder, once resolved, lies inside realRoot, and the file
// itself is a regular file of at most maxIndexedFileBytes. It returns the resolved path and its information.
func containedRegular(root string, realRoot string, relative string) (string, os.FileInfo, bool) {
	full := filepath.Join(root, filepath.FromSlash(relative))
	parent, err := filepath.EvalSymlinks(filepath.Dir(full))
	if err != nil || !isWithin(realRoot, parent) {
		return "", nil, false
	}
	full = filepath.Join(parent, filepath.Base(full))
	info, err := os.Lstat(full)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxIndexedFileBytes {
		return "", nil, false
	}
	return full, info, true
}

// isWithin reports whether path is root or lies below it. Both are expected to be resolved already.
func isWithin(root string, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// scoredSymbol pairs a symbol with its match score while ranking.
type scoredSymbol struct {
	symbol models.Symbol
	score  int
}

// rankSymbols keeps the symbols whose names match query and returns the best query.Limit() of them:
// higher score first, then by name, path and line (pure).
func rankSymbols(all []models.Symbol, query models.SymbolQuery) []models.Symbol {
	var hits []scoredSymbol
	for _, symbol := range all {
		if score, ok := models.SymbolNameScore(query.Text(), symbol.Name()); ok {
			hits = append(hits, scoredSymbol{symbol: symbol, score: score})
		}
	}
	slices.SortStableFunc(hits, func(a scoredSymbol, b scoredSymbol) int {
		if a.score != b.score {
			return b.score - a.score
		}
		if c := strings.Compare(a.symbol.Name(), b.symbol.Name()); c != 0 {
			return c
		}
		if c := strings.Compare(a.symbol.Path(), b.symbol.Path()); c != 0 {
			return c
		}
		return a.symbol.Line() - b.symbol.Line()
	})
	limit := min(len(hits), query.Limit())
	ranked := make([]models.Symbol, 0, limit)
	for _, hit := range hits[:limit] {
		ranked = append(ranked, hit.symbol)
	}
	return ranked
}
