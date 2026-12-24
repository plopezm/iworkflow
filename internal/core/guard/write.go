package guard

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// newDirPerm is the mode of a directory created to hold a written file.
const newDirPerm fs.FileMode = 0o755

// RealPath returns the real absolute location of path under root: symbolic links, ".." and "." are resolved as Confine
// resolves them. Unlike Confine it does not judge containment, so the location may lie outside root. Callers use it to
// name a path in a request or to open a granted path with OpenGranted. It fails with the same errors as Confine,
// except ErrOutsideRoot.
func RealPath(root, path string) (string, error) {
	_, resolved, err := resolvePath(root, path)
	if err != nil {
		return "", err
	}
	return resolved, nil
}

// WriteFileAtomic writes data to path under root. The file is first written to a temporary file in the same directory
// and then renamed over the target, so readers see the old or the new content, never a partial one. Missing parent
// directories are created inside root. The path is judged by the rules of Confine, and every step after that runs
// through os.Root, so a link swapped in after the check cannot lead the write out of root. A symbolic link leaf is
// replaced by its resolved target, never followed outside root.
//
// An existing regular file keeps its permission bits; a new file gets perm. Any failure removes the temporary file.
// WriteFileAtomic returns ErrOutsideRoot for an escape and ErrInvalidPath when the target exists and is not a regular
// file (a directory, a FIFO, a device).
func WriteFileAtomic(root, path string, data []byte, perm fs.FileMode) (retErr error) {
	realRoot, resolved, err := resolvePath(root, path)
	if err != nil {
		return err
	}
	if !within(realRoot, resolved) {
		return fmt.Errorf("%w: %s", ErrOutsideRoot, resolved)
	}
	rel, err := filepath.Rel(realRoot, resolved)
	if err != nil {
		return fmt.Errorf("relate %s to root: %w", resolved, err)
	}
	if rel == "." {
		return fmt.Errorf("%w: %s is the root itself", ErrInvalidPath, resolved)
	}
	dir, err := os.OpenRoot(realRoot)
	if err != nil {
		return fmt.Errorf("open root %s: %w", realRoot, err)
	}
	defer closeRoot(dir, &retErr)
	parent := filepath.Dir(rel)
	if err := mkdirAllIn(dir, parent); err != nil {
		return err
	}
	mode, err := targetMode(dir, rel, perm)
	if err != nil {
		return err
	}
	return replaceIn(dir, parent, filepath.Base(rel), data, mode)
}

// closeRoot closes dir and joins a close failure into the error the caller returns.
func closeRoot(dir *os.Root, retErr *error) {
	if err := dir.Close(); err != nil {
		*retErr = errors.Join(*retErr, fmt.Errorf("close root: %w", err))
	}
}

// mkdirAllIn creates rel and its missing ancestors inside dir. Every component must be a directory once created.
func mkdirAllIn(dir *os.Root, rel string) error {
	if rel == "." {
		return nil
	}
	current := ""
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		if err := dir.Mkdir(current, newDirPerm); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("create directory %s: %w", current, err)
		}
		info, err := dir.Stat(current)
		if err != nil {
			return fmt.Errorf("inspect directory %s: %w", current, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%w: %s is not a directory", ErrInvalidPath, current)
		}
	}
	return nil
}

// targetMode returns the mode a replaced file gets: an existing regular file keeps its permission bits, and a missing
// one gets perm. An existing entry that is not a regular file is refused, and so is a symbolic link leaf.
func targetMode(dir *os.Root, rel string, perm fs.FileMode) (fs.FileMode, error) {
	info, err := dir.Lstat(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return perm.Perm(), nil
	}
	if err != nil {
		return 0, fmt.Errorf("inspect %s: %w", rel, err)
	}
	if !info.Mode().IsRegular() {
		return 0, fmt.Errorf("%w: %s is not a regular file", ErrInvalidPath, rel)
	}
	return info.Mode().Perm(), nil
}

// replaceIn writes data to a temporary file in parent (relative to dir), sets mode, and renames it over name. The
// temporary file is created with O_EXCL and removed again when any step fails.
func replaceIn(dir *os.Root, parent string, name string, data []byte, mode fs.FileMode) (retErr error) {
	tmpName, err := tempName(parent, name)
	if err != nil {
		return err
	}
	tmp, err := dir.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create temporary file for %s: %w", name, err)
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if closeErr := tmp.Close(); err == nil && closeErr != nil {
		err = fmt.Errorf("close temporary file: %w", closeErr)
	}
	if err == nil {
		target := filepath.Join(parent, name)
		if renameErr := dir.Rename(tmpName, target); renameErr != nil {
			err = fmt.Errorf("rename over %s: %w", target, renameErr)
		}
	}
	if err != nil {
		if rmErr := dir.Remove(tmpName); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove temporary file: %w", rmErr))
		}
		return fmt.Errorf("write %s atomically: %w", name, err)
	}
	return nil
}

// tempName returns an unpredictable name for a temporary file next to name, inside parent.
func tempName(parent string, name string) (string, error) {
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", fmt.Errorf("generate temporary name: %w", err)
	}
	return filepath.Join(parent, "."+name+".iwf-"+hex.EncodeToString(random[:])+".tmp"), nil
}
