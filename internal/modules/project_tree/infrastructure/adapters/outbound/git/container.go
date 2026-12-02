package git

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// containerRepos reports whether root is a container of repositories and, if so, returns the names
// of its child repositories in directory-name order. A container has no .git entry of its own and at
// least one immediate subdirectory with a .git entry (a folder or a worktree-style file). Detection
// only reads the file system and never asks git, so a container placed inside another repository is
// still a container. Hidden folders, plain folders and symlinks are never children.
func containerRepos(root string) ([]string, bool) {
	if hasGitEntry(root) {
		return nil, false
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, false
	}
	var children []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if hasGitEntry(filepath.Join(root, name)) {
			children = append(children, name)
		}
	}
	return children, len(children) > 0
}

// hasGitEntry reports whether dir has a .git entry of its own, folder or file.
func hasGitEntry(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// childPath prefixes a path of the child repository child with the folder it lives in (pure).
func childPath(child string, relative string) string {
	return child + "/" + relative
}

// gitRefused is git exiting non-zero on a folder it cannot read as a repository. stderr says why.
type gitRefused struct {
	stderr string
}

func (e gitRefused) Error() string {
	return e.stderr
}

// collectChildren runs read on every child repository of root, in order, and joins what they return,
// each item prefixed by its child folder. A child that cannot be read is skipped with a warning that
// names its folder and the error, so one broken repository does not hide its healthy siblings. The
// error is returned only when every child fails.
func collectChildren[T any](
	ctx context.Context,
	root string,
	children []string,
	read func(ctx context.Context, dir string) ([]T, error),
	prefix func(child string, item T) T,
) ([]T, error) {
	items := []T{}
	failures := make([]error, 0, len(children))
	for _, child := range children {
		listed, err := read(ctx, filepath.Join(root, child))
		if err != nil {
			slog.WarnContext(ctx, "skipping child repository that git cannot read", "repo", child, "error", err)
			failures = append(failures, fmt.Errorf("%s: %w", child, err))
			continue
		}
		for _, item := range listed {
			items = append(items, prefix(child, item))
		}
	}
	if len(failures) > 0 && len(failures) == len(children) {
		return nil, errors.Join(failures...)
	}
	return items, nil
}
