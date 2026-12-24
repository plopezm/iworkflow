package irelay

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var (
	// ErrInvalidPath reports a workspace path that is malformed for the protocol: absolute, containing a
	// traversal, a backslash, a drive letter, a control byte or a name Windows cannot store.
	ErrInvalidPath error = errors.New("invalid workspace path")

	// ErrOutsideRoots reports a path that, once symlinks are resolved, lands outside every allowed root.
	ErrOutsideRoots error = errors.New("path is outside the allowed roots")
)

// Roots is the set of directories the node may work inside. A workspace path is confined to them after symlinks
// are resolved, so a link inside a root cannot reach a folder outside it.
type Roots struct {
	dirs []string
}

// NewRoots validates the directories and stores their symlink-free absolute paths. At least one is required.
func NewRoots(dirs []string) (Roots, error) {
	if len(dirs) == 0 {
		return Roots{}, errors.New("at least one root is required (--root or IRELAY_ROOTS)")
	}
	resolved := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		path, err := resolveRoot(dir)
		if err != nil {
			return Roots{}, err
		}
		resolved = append(resolved, path)
	}
	return Roots{dirs: resolved}, nil
}

// Dirs returns a copy of the resolved root directories.
func (r Roots) Dirs() []string {
	return slices.Clone(r.dirs)
}

func resolveRoot(dir string) (string, error) {
	switch {
	case dir == "":
		return "", errors.New("a root is empty")
	case !filepath.IsAbs(dir):
		return "", fmt.Errorf("root %q must be an absolute path", dir)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("root %q does not exist", dir)
	}
	if err != nil {
		return "", fmt.Errorf("resolve root %q: %w", dir, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("inspect root %q: %w", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("root %q is not a directory", dir)
	}
	return filepath.Clean(resolved), nil
}

// Resolve turns a workspace-relative, forward-slash path into an OS path inside one of the roots. A path that exists
// is returned under the first root that holds it. A path that exists nowhere is returned under the first root that
// can contain it, so the caller can create it. The empty path and "." name the root itself.
func (r Roots) Resolve(rel string) (string, error) {
	if err := validateRel(rel); err != nil {
		return "", err
	}
	var fallback string
	var rejections []error
	for _, root := range r.dirs {
		candidate := filepath.Join(root, filepath.FromSlash(rel))
		resolved, exists, err := realPath(candidate)
		if err != nil {
			rejections = append(rejections, err)
			continue
		}
		if !within(root, resolved) {
			rejections = append(rejections, fmt.Errorf("%q resolves to %q, outside %q", rel, resolved, root))
			continue
		}
		if exists {
			return resolved, nil
		}
		if fallback == "" {
			fallback = resolved
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	if len(rejections) == 0 {
		return "", fmt.Errorf("%w: %q", ErrOutsideRoots, rel)
	}
	return "", fmt.Errorf("%w: %q: %w", ErrOutsideRoots, rel, errors.Join(rejections...))
}

// realPath resolves the symlinks of the deepest existing ancestor of candidate and appends the missing rest. It
// reports whether candidate itself exists. A symlink that cannot be resolved (dangling, looping) is an error, never
// a missing path: creating through it would write wherever it points.
func realPath(candidate string) (string, bool, error) {
	current := candidate
	var missing []string
	for {
		_, err := os.Lstat(current)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", false, fmt.Errorf("inspect %q: %w", current, err)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false, fmt.Errorf("no existing folder above %q", candidate)
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
	resolved, err := filepath.EvalSymlinks(current)
	if err != nil {
		return "", false, fmt.Errorf("resolve %q: %w", current, err)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		resolved = filepath.Join(resolved, missing[i])
	}
	return resolved, len(missing) == 0, nil
}

// within reports whether path is root or lies below it. Both are expected to be resolved already.
func within(root string, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// validateRel enforces one rule set on every OS, so a workspace path means the same thing on Linux, macOS and
// Windows: no absolute or drive-letter paths, no backslashes, no colons, no traversal, no control bytes and no
// names Windows cannot store.
func validateRel(rel string) error {
	for _, r := range rel {
		if r == 0 {
			return fmt.Errorf("%w: contains a NUL byte", ErrInvalidPath)
		}
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%w: contains a control character", ErrInvalidPath)
		}
	}
	if strings.ContainsAny(rel, `\:`) {
		return fmt.Errorf("%w: %q must use forward slashes and no backslashes or colons", ErrInvalidPath, rel)
	}
	if strings.HasPrefix(rel, "/") {
		return fmt.Errorf("%w: %q must be relative to the workspace", ErrInvalidPath, rel)
	}
	if rel == "" || rel == "." {
		return nil
	}
	for _, segment := range strings.Split(rel, "/") {
		if err := validateSegment(segment); err != nil {
			return fmt.Errorf("%w: %q: %w", ErrInvalidPath, rel, err)
		}
	}
	return nil
}

func validateSegment(segment string) error {
	switch {
	case segment == "":
		return errors.New("empty path segment")
	case segment == ".":
		return errors.New("'.' segments are not allowed")
	case segment == "..":
		return errors.New("'..' traversal is not allowed")
	case strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " "):
		return errors.New("names must not end with a dot or a space")
	case isReservedWindowsName(segment):
		return fmt.Errorf("%q is a reserved name on Windows", segment)
	}
	return nil
}

// isReservedWindowsName matches the device names Windows reserves, with or without an extension, in any case.
func isReservedWindowsName(segment string) bool {
	stem := strings.ToUpper(segment)
	if dot := strings.IndexByte(stem, '.'); dot >= 0 {
		stem = stem[:dot]
	}
	switch stem {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	for _, device := range []string{"COM", "LPT"} {
		if !strings.HasPrefix(stem, device) {
			continue
		}
		switch strings.TrimPrefix(stem, device) {
		case "1", "2", "3", "4", "5", "6", "7", "8", "9", "¹", "²", "³":
			return true
		}
	}
	return false
}
