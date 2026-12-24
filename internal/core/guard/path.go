package guard

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// maxSymlinkHops bounds the symbolic links one resolution follows, so a loop fails instead of hanging.
const maxSymlinkHops int = 40

// Confine returns the real absolute location of path, and nil only when that location is inside the real location
// of root. A relative path is resolved against root. Symbolic links, "..", "." and repeated slashes are resolved the
// way the kernel resolves them: ".." is applied after the link it follows, never lexically.
//
// A target that does not exist yet is judged by its deepest existing ancestor plus the missing tail. The tail is
// cleaned lexically, and it must not climb out of that ancestor ("..") after cleaning.
//
// Confine only judges a path; it holds nothing open. The judged location can change between the check and a later
// use (time-of-check/time-of-use). Reads and writes must go through Open, which performs the final traversal with
// os.Root, so a symbolic link swapped in after the check cannot lead out of root. Confine alone is not a sufficient
// guard for file access.
//
// Errors: ErrOutsideRoot for an escape; ErrInvalidRoot for an empty, relative, NUL-containing, missing or non-directory
// root; ErrInvalidPath for an empty or NUL-containing path or a symbolic-link loop.
func Confine(root, path string) (string, error) {
	realRoot, resolved, err := resolvePath(root, path)
	if err != nil {
		return "", err
	}
	if !within(realRoot, resolved) {
		return "", fmt.Errorf("%w: %s", ErrOutsideRoot, resolved)
	}
	return resolved, nil
}

// ErrHardLinked reports a regular file that has more than one name. Open refuses it for reads and writes alike: the link
// count does not say where the other names are, so a link to a file outside the root cannot be told from one inside.
// It is the price of failing closed. The way out is to copy the file or remove the extra link. It matches
// ErrInvalidPath too.
var ErrHardLinked error = fmt.Errorf("%w: hard-linked file", ErrInvalidPath)

// Open opens path under root with the given flag and permission, as os.OpenFile does. The path is judged by the same
// rules as Confine, then the open runs through os.Root, which refuses any traversal that would leave root, including
// a link created after the check. Open only opens paths inside root; a path outside root that a grant allows is not
// opened here. A regular file with more than one hard link is refused with ErrHardLinked. The caller closes the returned
// file.
func Open(root, path string, flag int, perm fs.FileMode) (*os.File, error) {
	realRoot, resolved, err := resolvePath(root, path)
	if err != nil {
		return nil, err
	}
	if !within(realRoot, resolved) {
		return nil, fmt.Errorf("%w: %s", ErrOutsideRoot, resolved)
	}
	rel, err := filepath.Rel(realRoot, resolved)
	if err != nil {
		return nil, fmt.Errorf("relate %s to root: %w", resolved, err)
	}
	dir, err := os.OpenRoot(realRoot)
	if err != nil {
		return nil, fmt.Errorf("open root %s: %w", realRoot, err)
	}
	// The root handle is only used to reach the file; closing it cannot lose data already written.
	defer func() { _ = dir.Close() }()
	// O_NONBLOCK keeps a FIFO inside the root from hanging the caller until someone opens the other end; it has no
	// effect on regular files and directories.
	// O_TRUNC waits until the link count is known: truncating a file that another name shares would reach past the root.
	file, err := dir.OpenFile(rel, flag&^os.O_TRUNC|syscall.O_NONBLOCK, perm)
	if err != nil {
		return nil, fmt.Errorf("open %s under root: %w", rel, err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("stat %s under root: %w", rel, err)
	}
	if !info.Mode().IsRegular() && !info.IsDir() {
		_ = file.Close()
		return nil, fmt.Errorf("%w: %s is not a regular file or directory", ErrInvalidPath, rel)
	}
	// A regular file with more than one name is refused for reads as well as writes: Nlink does not say where the other
	// names are, so a link to a file outside the root cannot be told from one inside. Failing closed costs reads of
	// legitimately hard-linked files. The check precedes any truncation, which is done here and not by the open.
	if info.Mode().IsRegular() && hasOtherLinks(info) {
		_ = file.Close()
		return nil, fmt.Errorf("%w: %s has more than one name (hard link). The guard refuses to open such a file, even to read it, because it cannot tell whether another name leads outside this directory. Copy the file or remove the extra link", ErrHardLinked, rel)
	}
	if flag&os.O_TRUNC != 0 && info.Mode().IsRegular() {
		if err := file.Truncate(0); err != nil {
			_ = file.Close()
			return nil, fmt.Errorf("truncate %s under root: %w", rel, err)
		}
	}
	return file, nil
}

// resolvePath validates root and path, and returns the real root and the real location of path. It does not decide
// containment; callers do.
func resolvePath(root, path string) (string, string, error) {
	if root == "" || !filepath.IsAbs(root) || strings.ContainsRune(root, 0) {
		return "", "", fmt.Errorf("%w: root must be a non-empty absolute path without NUL bytes", ErrInvalidRoot)
	}
	if filepath.Clean(root) == string(filepath.Separator) {
		return "", "", fmt.Errorf("%w: root must not be the filesystem root", ErrInvalidRoot)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", fmt.Errorf("%w: resolve root: %w", ErrInvalidRoot, err)
	}
	info, err := os.Stat(realRoot)
	if err != nil {
		return "", "", fmt.Errorf("%w: stat root: %w", ErrInvalidRoot, err)
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("%w: %s is not a directory", ErrInvalidRoot, realRoot)
	}
	if path == "" || strings.ContainsRune(path, 0) {
		return "", "", fmt.Errorf("%w: path must be non-empty and contain no NUL bytes", ErrInvalidPath)
	}
	absolute := path
	if !filepath.IsAbs(path) {
		absolute = realRoot + string(filepath.Separator) + path
	}
	resolved, err := walk(absolute)
	if err != nil {
		return "", "", err
	}
	return realRoot, resolved, nil
}

// walk resolves abs component by component, the way the kernel does. Each component is looked up without following
// it; a symbolic link is expanded in place, so ".." that follows it applies to the link's target. Only the tail that
// does not exist is cleaned lexically, because nothing in it can be a link.
func walk(abs string) (string, error) {
	pending := splitPath(abs)
	current := string(filepath.Separator)
	hops := 0
	for len(pending) > 0 {
		part := pending[0]
		pending = pending[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			current = filepath.Dir(current)
			continue
		}
		next := filepath.Join(current, part)
		info, err := os.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) {
			return joinMissing(current, append([]string{part}, pending...))
		}
		if err != nil {
			return "", fmt.Errorf("inspect %s: %w", next, err)
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			current = next
			continue
		}
		hops++
		if hops > maxSymlinkHops {
			return "", fmt.Errorf("%w: more than %d symbolic links", ErrInvalidPath, maxSymlinkHops)
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", fmt.Errorf("read link %s: %w", next, err)
		}
		if filepath.IsAbs(target) {
			current = string(filepath.Separator)
		}
		pending = append(splitPath(target), pending...)
	}
	return current, nil
}

// joinMissing appends a tail that does not exist to its existing ancestor. The tail is cleaned lexically; if the result
// still starts with "..", the path climbs out of the ancestor and is refused.
func joinMissing(base string, tail []string) (string, error) {
	cleaned := filepath.Join(tail...)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: missing path climbs out via a parent reference", ErrOutsideRoot)
	}
	return filepath.Join(base, cleaned), nil
}

// within reports whether target equals root or lies under it. Both must be clean absolute paths.
func within(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func splitPath(p string) []string {
	return strings.Split(p, string(filepath.Separator))
}
