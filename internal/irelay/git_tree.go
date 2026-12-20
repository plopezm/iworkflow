package irelay

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"iworkflow/internal/core/relayproto"
)

// treeHiddenEntry is the one entry a listing never shows: the git metadata of the worktree, as the master's tree never has.
const treeHiddenEntry string = ".git"

// worktreeTree answers one folder of a task worktree of this node.
func (h *GitHandler) worktreeTree(w http.ResponseWriter, r *http.Request) {
	result, err := h.tree(r)
	h.answer(w, r, result, err)
}

// tree lists one folder of a task worktree. The worktree must be a worktree of this node inside the roots, and the folder
// must stay inside it once symlinks are resolved: a link that leaves the worktree is never followed.
func (h *GitHandler) tree(r *http.Request) (relayproto.WorktreeTreeResult, error) {
	var req relayproto.WorktreeTreeRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.WorktreeTreeResult{}, err
	}
	dir := req.Dir
	if dir == "." {
		dir = ""
	}
	if err := validateRel(dir); err != nil {
		return relayproto.WorktreeTreeResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "the folder is not a valid workspace path").withCause(err)
	}
	folder, err := h.worktreeTarget(req.Path)
	if err != nil {
		return relayproto.WorktreeTreeResult{}, err
	}
	if !isWorktreeFolder(folder) {
		return relayproto.WorktreeTreeResult{}, newAPIError(http.StatusNotFound, relayproto.CodeInvalidPath, "%s is not a worktree of this node", req.Path)
	}
	target := folder
	if dir != "" {
		target, err = h.roots.Resolve(req.Path + "/" + dir)
		if err != nil {
			return relayproto.WorktreeTreeResult{}, mapResolveError(err)
		}
	}
	if !within(folder, target) {
		return relayproto.WorktreeTreeResult{}, newAPIError(http.StatusForbidden, relayproto.CodeOutsideRoots, "%s is outside the task worktree", req.Dir)
	}
	info, err := os.Stat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return relayproto.WorktreeTreeResult{}, newAPIError(http.StatusNotFound, relayproto.CodeInvalidPath, "%s is not a folder of the worktree", req.Dir)
	}
	if err != nil {
		return relayproto.WorktreeTreeResult{}, fmt.Errorf("inspect the folder %s: %w", target, err)
	}
	if !info.IsDir() {
		return relayproto.WorktreeTreeResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "%s is not a folder", req.Dir)
	}
	entries, err := listTreeFolder(folder, target, dir)
	if err != nil {
		return relayproto.WorktreeTreeResult{}, err
	}
	return relayproto.WorktreeTreeResult{Entries: entries}, nil
}

// listTreeFolder lists one folder: target is its resolved path, folder the worktree it must stay in, and dir its path
// relative to the worktree. A folder over the cap is refused, and so is a link that leaves the worktree or dangles, which
// is skipped.
func listTreeFolder(folder string, target string, dir string) ([]relayproto.TreeEntry, error) {
	file, err := os.Open(target)
	if err != nil {
		return nil, fmt.Errorf("open the folder %s: %w", target, err)
	}
	defer file.Close() //nolint:errcheck // read-only folder
	// One more than the cap, plus the git entry, is read: enough to know the folder is over the cap without reading all of it.
	items, err := file.ReadDir(relayproto.MaxTreeEntries + 2)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("read the folder %s: %w", target, err)
	}
	visible := make([]fs.DirEntry, 0, len(items))
	for _, item := range items {
		if item.Name() != treeHiddenEntry {
			visible = append(visible, item)
		}
	}
	if len(visible) > relayproto.MaxTreeEntries {
		return nil, newAPIError(http.StatusRequestEntityTooLarge, relayproto.CodeTooManyEntries, "the folder has more than %d entries", relayproto.MaxTreeEntries)
	}
	entries := make([]relayproto.TreeEntry, 0, len(visible))
	for _, item := range visible {
		entryPath := filepath.Join(target, item.Name())
		resolved, err := filepath.EvalSymlinks(entryPath)
		if err != nil || !within(folder, resolved) {
			continue
		}
		info, err := os.Stat(resolved)
		if err != nil {
			continue
		}
		name := strings.ToValidUTF8(item.Name(), "\uFFFD")
		entries = append(entries, relayproto.TreeEntry{Name: name, Path: joinTreePath(dir, name), Directory: info.IsDir()})
	}
	slices.SortFunc(entries, compareTreeEntries)
	return entries, nil
}

// joinTreePath appends name to a forward-slash folder of the worktree; the empty folder is the worktree root.
func joinTreePath(dir string, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

// compareTreeEntries puts the folders first, then orders by name without case, then by exact name.
func compareTreeEntries(a relayproto.TreeEntry, b relayproto.TreeEntry) int {
	return cmp.Or(
		cmp.Compare(treeRank(a.Directory), treeRank(b.Directory)),
		strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
		strings.Compare(a.Name, b.Name),
	)
}

// treeRank puts folders before files.
func treeRank(directory bool) int {
	if directory {
		return 0
	}
	return 1
}
