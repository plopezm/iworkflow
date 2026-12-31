package contentsearch

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// candidates lists the files under dir that the walker may scan, relative to dir, `/`-separated and in path order.
// Like ripgrep, it honours .gitignore: inside a git worktree git lists the files that no ignore rule matches, the
// nested ignore files and the exclude files included, and a tracked file that an ignore rule matches stays out. Outside
// a repository nothing is ignored, as ripgrep does without one. A child repository in a folder that is not a repository
// is listed by git on its own.
func candidates(ctx context.Context, dir string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("search cancelled: %w", err)
	}
	listed, inRepo := gitCandidates(ctx, dir)
	if !inRepo {
		return walkCandidates(ctx, dir)
	}
	files := make([]string, 0, len(listed))
	for _, entry := range listed {
		if !strings.HasSuffix(entry, "/") {
			files = append(files, entry)
			continue
		}
		// git names an untracked child repository by its folder; its own listing is the one that honours its ignores.
		nested, err := candidates(ctx, filepath.Join(dir, filepath.FromSlash(entry)))
		if err != nil {
			return nil, err
		}
		files = appendUnder(files, entry, nested)
	}
	slices.Sort(files)
	return files, nil
}

// walkCandidates walks dir without any ignore rule, as the walker always did, and lists its regular files. The
// directories in skippedDirs are not entered, and a child repository is listed through candidates.
func walkCandidates(ctx context.Context, dir string) ([]string, error) {
	var files []string
	walkErr := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // unreadable entries are skipped, as ripgrep does
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("search cancelled: %w", ctxErr)
		}
		if path == dir {
			return nil
		}
		relative, relErr := filepath.Rel(dir, path)
		if relErr != nil {
			return nil //nolint:nilerr // a path outside dir cannot happen under WalkDir(dir)
		}
		name := filepath.ToSlash(relative)
		if entry.IsDir() {
			if _, skip := skippedDirs[entry.Name()]; skip {
				return filepath.SkipDir
			}
			if hasGitEntry(path) {
				nested, nestedErr := candidates(ctx, path)
				if nestedErr != nil {
					return nestedErr
				}
				files = appendUnder(files, name+"/", nested)
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() {
			files = append(files, name)
		}
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("walk project: %w", walkErr)
	}
	slices.Sort(files)
	return files, nil
}

// gitCandidates returns the files git sees under dir that ripgrep would search: the tracked and the untracked files,
// minus the tracked files that an ignore rule matches and the directories in skippedDirs. inRepo is false when git
// does not know dir.
func gitCandidates(ctx context.Context, dir string) ([]string, bool) {
	listed, ok := gitFields(ctx, dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if !ok {
		return nil, false
	}
	ignored, ok := gitFields(ctx, dir, "ls-files", "-z", "--cached", "--ignored", "--exclude-standard")
	if !ok {
		return nil, false
	}
	drop := make(map[string]struct{}, len(ignored))
	for _, path := range ignored {
		drop[path] = struct{}{}
	}
	files := make([]string, 0, len(listed))
	for _, entry := range listed {
		if _, dropped := drop[entry]; dropped || inSkippedDir(entry) {
			continue
		}
		files = append(files, entry)
	}
	return files, true
}

// gitFields runs git in dir and returns the NUL-separated fields of its output. ok is false when git fails, which is
// what it does for a folder that is not in a repository.
func gitFields(ctx context.Context, dir string, args ...string) ([]string, bool) {
	//nolint:gosec // fixed git arguments; dir is the directory being searched
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return nil, false
	}
	fields := make([]string, 0)
	for _, field := range strings.Split(string(out), "\x00") {
		if field != "" {
			fields = append(fields, field)
		}
	}
	return fields, true
}

// inSkippedDir reports whether a `/`-separated path lies under a directory in skippedDirs (pure). The file name itself
// does not count, as the walker only skips directories.
func inSkippedDir(relative string) bool {
	parts := strings.Split(relative, "/")
	for _, part := range parts[:len(parts)-1] {
		if _, skip := skippedDirs[part]; skip {
			return true
		}
	}
	return false
}

// hasGitEntry reports whether dir holds a .git entry, a directory or the file of a worktree.
func hasGitEntry(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// appendUnder adds every path of nested under prefix, a `/`-separated folder ending in "/" (pure).
func appendUnder(files []string, prefix string, nested []string) []string {
	for _, path := range nested {
		files = append(files, prefix+path)
	}
	return files
}
