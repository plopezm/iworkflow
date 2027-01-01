package symbols

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// blobSymbol is a declaration of a file content, without its path: the path is the entry that points at the content.
type blobSymbol struct {
	Name string
	Kind string
	Line int
}

// blobImport is an import of a file content, without its path.
type blobImport struct {
	Target string
	Line   int
}

// blobFacts is what the index keeps of one file content for one extension. Skipped marks a content the index does
// not read (binary, too large, not a regular file): such files are left out of every listing.
type blobFacts struct {
	Skipped bool
	Symbols []blobSymbol
	Imports []blobImport
}

// fileStat is what a refresh remembers of a listed file: its size and modification time when it was hashed, and the
// blob it hashed to. An unchanged file is not hashed again.
type fileStat struct {
	size  int64
	mtime int64
	blob  string
}

// workspaceIndex is the index of one workspace, shared by its checkout and by its task worktrees. Content is kept once,
// as blobs keyed by their git hash; the main checkout records its own listing as base, and every other worktree records
// only the entries that differ from base, with "" for a file the worktree deleted.
//
// Searches read it under mu. Refreshes of a workspace are serialized, so only they write it, and they read blobs and stats
// without the lock: they take it only to publish what they changed.
type workspaceIndex struct {
	key string

	mu       sync.RWMutex
	main     string
	base     map[string]string
	overlays map[string]map[string]string
	blobs    map[string]blobFacts

	// Memory only: the stat cache of each root and the count of its completed refreshes.
	stats     map[string]map[string]fileStat
	refreshes map[string]int
}

// newWorkspaceIndex builds an empty index of the workspace key.
func newWorkspaceIndex(key string) *workspaceIndex {
	return &workspaceIndex{
		key:       key,
		overlays:  map[string]map[string]string{},
		blobs:     map[string]blobFacts{},
		stats:     map[string]map[string]fileStat{},
		refreshes: map[string]int{},
	}
}

// has reports whether the index holds a listing of root.
func (x *workspaceIndex) has(root string) bool {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.hasLocked(root)
}

func (x *workspaceIndex) hasLocked(root string) bool {
	if root == x.main && x.base != nil {
		return true
	}
	_, ok := x.overlays[root]
	return ok
}

// symbolsOf returns the declarations of root, with the paths of root, and false when the index holds no listing of root.
func (x *workspaceIndex) symbolsOf(root string) ([]models.Symbol, bool) {
	x.mu.RLock()
	defer x.mu.RUnlock()
	if !x.hasLocked(root) {
		return nil, false
	}
	var out []models.Symbol
	x.eachEntry(root, func(path string, id string) bool {
		for _, declared := range x.blobs[id].Symbols {
			symbol, err := models.NewSymbol(declared.Name, models.SymbolKind(declared.Kind), path, declared.Line)
			if err != nil {
				continue
			}
			out = append(out, symbol)
			if len(out) >= maxIndexedSymbols {
				return false
			}
		}
		return true
	})
	return out, true
}

// statusOf reports the completed refreshes of root and the files it holds.
func (x *workspaceIndex) statusOf(root string) (int, int) {
	x.mu.RLock()
	defer x.mu.RUnlock()
	files := 0
	x.eachEntry(root, func(string, string) bool {
		files++
		return true
	})
	return x.refreshes[root], files
}

// eachEntry calls yield for every file of root with the blob it holds, until yield returns false. It expects x.mu held.
func (x *workspaceIndex) eachEntry(root string, yield func(path string, id string) bool) {
	if root == x.main {
		for path, id := range x.base {
			if !yield(path, id) {
				return
			}
		}
		return
	}
	overlay := x.overlays[root]
	for path, id := range x.base {
		if changed, differs := overlay[path]; differs {
			if changed != "" && !yield(path, changed) {
				return
			}
			continue
		}
		if !yield(path, id) {
			return
		}
	}
	for path, id := range overlay {
		if _, inBase := x.base[path]; !inBase && id != "" && !yield(path, id) {
			return
		}
	}
}

// overlayRoots lists the worktrees that hold an overlay, in order.
func (x *workspaceIndex) overlayRoots() []string {
	x.mu.RLock()
	defer x.mu.RUnlock()
	roots := make([]string, 0, len(x.overlays))
	for root := range x.overlays {
		roots = append(roots, root)
	}
	slices.Sort(roots)
	return roots
}

// statsOf returns the stat cache of root. Only refreshes call it, and they run one at a time.
func (x *workspaceIndex) statsOf(root string) map[string]fileStat {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.stats[root]
}

// commit publishes the listing of root that a refresh built. The main checkout replaces base; any other worktree records
// its difference from base. Blobs nothing references any more are dropped.
func (x *workspaceIndex) commit(root string, main bool, listing map[string]string, stats map[string]fileStat, fresh map[string]blobFacts) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for id, facts := range fresh {
		x.blobs[id] = facts
	}
	x.stats[root] = stats
	if main {
		x.main = root
		x.base = listing
	} else {
		x.overlays[root] = overlayOf(listing, x.base)
	}
	x.refreshes[root]++
	x.pruneLocked()
}

// dropRoot forgets the listing of a worktree that no longer exists on disk.
func (x *workspaceIndex) dropRoot(root string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.overlays, root)
	delete(x.stats, root)
	if root == x.main {
		x.main = ""
		x.base = nil
	}
	x.pruneLocked()
}

// pruneLocked drops the blobs that neither the base nor an overlay references. It expects x.mu held.
func (x *workspaceIndex) pruneLocked() {
	referenced := map[string]bool{}
	for _, id := range x.base {
		referenced[id] = true
	}
	for _, overlay := range x.overlays {
		for _, id := range overlay {
			if id != "" {
				referenced[id] = true
			}
		}
	}
	for id := range x.blobs {
		if !referenced[id] {
			delete(x.blobs, id)
		}
	}
}

// overlayOf returns what listing holds that base does not: the files it adds or changes, and "" for the files of base it
// lacks (pure).
func overlayOf(listing map[string]string, base map[string]string) map[string]string {
	overlay := map[string]string{}
	for path, id := range listing {
		if base[path] != id {
			overlay[path] = id
		}
	}
	for path := range base {
		if _, ok := listing[path]; !ok {
			overlay[path] = ""
		}
	}
	return overlay
}

// blobID is the key of the facts of a file: its git blob hash and its extension, since the extension picks the rules.
func blobID(relative string, hash string) string {
	return strings.ToLower(filepath.Ext(relative)) + ":" + hash
}

// factsOf extracts the facts of one file content, without the path.
func factsOf(relative string, content []byte) blobFacts {
	declared, imports := extractFacts(relative, content)
	facts := blobFacts{}
	for _, symbol := range declared {
		facts.Symbols = append(facts.Symbols, blobSymbol{Name: symbol.Name(), Kind: string(symbol.Kind()), Line: symbol.Line()})
	}
	for _, imported := range imports {
		facts.Imports = append(facts.Imports, blobImport{Target: imported.Target(), Line: imported.Line()})
	}
	return facts
}

// readFacts reads a listed file and extracts its facts, or marks its content skipped when the index does not read it.
func readFacts(root string, realRoot string, relative string) blobFacts {
	content, ok := readIndexable(root, realRoot, relative)
	if !ok {
		return blobFacts{Skipped: true}
	}
	return factsOf(relative, content)
}

// listRoot lists the supported files of root and works out their blobs. A file whose size and modification time are as
// the stat cache remembers is not hashed again. The others are hashed in one git process, and only the contents of blobs
// the index does not hold yet are read. It returns the listing of root (path to blob), its stat cache and the facts it
// read.
func listRoot(ctx context.Context, root string, realRoot string, previous map[string]fileStat, blobs map[string]blobFacts) (map[string]string, map[string]fileStat, map[string]blobFacts, error) {
	files, err := gitListedFiles(ctx, root)
	if err != nil {
		return nil, nil, nil, err
	}
	known := func(id string, fresh map[string]blobFacts) (blobFacts, bool) {
		if facts, ok := fresh[id]; ok {
			return facts, true
		}
		facts, ok := blobs[id]
		return facts, ok
	}
	fresh := map[string]blobFacts{}
	stats := map[string]fileStat{}
	var toHash []string
	var pending []fileStat
	candidates := 0
	for _, relative := range files {
		if _, supported := rulesFor(relative); !supported {
			continue
		}
		candidates++
		if candidates > maxIndexedFiles {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, fmt.Errorf("symbol index cancelled: %w", err)
		}
		// hash-object reads one path per line, so a name with a line break cannot be hashed and is not indexed.
		if strings.ContainsAny(relative, "\r\n") {
			continue
		}
		_, info, ok := containedRegular(root, realRoot, relative)
		if !ok {
			continue
		}
		stat := fileStat{size: info.Size(), mtime: info.ModTime().UnixNano()}
		if old, seen := previous[relative]; seen && old.size == stat.size && old.mtime == stat.mtime {
			if _, usable := known(old.blob, fresh); usable {
				stats[relative] = old
				continue
			}
		}
		toHash = append(toHash, relative)
		pending = append(pending, stat)
	}
	hashes, err := hashFiles(ctx, root, toHash)
	if err != nil {
		return nil, nil, nil, err
	}
	for index, relative := range toHash {
		stat := pending[index]
		stat.blob = blobID(relative, hashes[index])
		if _, ok := known(stat.blob, fresh); !ok {
			fresh[stat.blob] = readFacts(root, realRoot, relative)
		}
		stats[relative] = stat
	}
	listing := make(map[string]string, len(stats))
	for relative, stat := range stats {
		facts, ok := known(stat.blob, fresh)
		if ok && !facts.Skipped {
			listing[relative] = stat.blob
		}
	}
	return listing, stats, fresh, nil
}

// hashFiles returns the git blob hash of each path, in order, with one git process. The hashes follow the clean filters
// of git, so a file hashes as git would store it. Paths are relative to root, and no path is passed through a shell.
func hashFiles(ctx context.Context, root string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	//nolint:gosec // argv only: root is an absolute project path and the paths are read from stdin, never a shell.
	cmd := exec.CommandContext(ctx, "git", "-C", root, "hash-object", "--stdin-paths")
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\n") + "\n")
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("hash files: %w", ctxErr)
		}
		return nil, fmt.Errorf("hash files with git: %w", err)
	}
	hashes := strings.Fields(string(out))
	if len(hashes) != len(paths) {
		return nil, fmt.Errorf("hash files with git: %d hashes for %d files", len(hashes), len(paths))
	}
	return hashes, nil
}

// removedRoot reports whether a root is gone from disk, so its listing can be dropped.
func removedRoot(root string) bool {
	_, err := os.Stat(root)
	return os.IsNotExist(err)
}
