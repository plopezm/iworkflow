package git

import (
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
