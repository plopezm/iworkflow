package guard

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// OpenGranted opens a file outside the actor's root that the user has granted. It is the only way to reach such a
// file, and it must be called only after Authorize returned nil for the same path. The path must be absolute; its
// symbolic links are resolved first, so the grant is checked and used on the real file.
//
// Only regular files open. A directory, a FIFO or a device is refused. O_NONBLOCK keeps a FIFO from blocking the
// caller until its other end opens; it has no effect on regular files.
//
// This access is time-of-check/time-of-use: the real path is resolved and opened in two steps, so a link swapped
// between the grant and the open can change the file that opens. The accepted reason: the user explicitly granted
// this path, and the grant names the file, not a directory tree. Inside the root, use Open, which has no such gap.
func OpenGranted(path string, flag int, perm fs.FileMode) (*os.File, error) {
	resolved, err := grantedPath(path)
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(resolved, flag|syscall.O_NONBLOCK, perm)
	if err != nil {
		return nil, fmt.Errorf("open granted %s: %w", resolved, err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("stat granted %s: %w", resolved, err)
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, fmt.Errorf("%w: granted %s is not a regular file", ErrInvalidPath, resolved)
	}
	// The path must still lead to the file that was opened: a swap between the check and the open is refused.
	if again, err := grantedPath(path); err != nil || again != resolved {
		_ = file.Close()
		return nil, fmt.Errorf("%w: granted %s changed while it was opened", ErrInvalidPath, resolved)
	}
	if now, err := os.Stat(resolved); err != nil || !os.SameFile(info, now) {
		_ = file.Close()
		return nil, fmt.Errorf("%w: granted %s changed while it was opened", ErrInvalidPath, resolved)
	}
	return file, nil
}

// WriteGranted replaces the regular file at path, which the user has granted, with data. It is atomic in the same way
// as WriteFileAtomic: a temporary file next to the granted file is written and renamed over it. The parent directory
// must already exist; WriteGranted creates nothing else. Like OpenGranted, it must be called only after Authorize
// returned nil, and it is time-of-check/time-of-use for the same reason.
//
// An existing file keeps its permission bits; a new file gets perm. The temporary file is a transient sibling of the
// granted file and is removed when the write fails.
func WriteGranted(path string, data []byte, perm fs.FileMode) (retErr error) {
	resolved, err := grantedPath(path)
	if err != nil {
		return err
	}
	parent, name := filepath.Dir(resolved), filepath.Base(resolved)
	if name == "." || name == string(filepath.Separator) {
		return fmt.Errorf("%w: %s is not a file", ErrInvalidPath, resolved)
	}
	dir, err := os.OpenRoot(parent)
	if err != nil {
		return fmt.Errorf("open directory of granted %s: %w", resolved, err)
	}
	defer closeRoot(dir, &retErr)
	mode, err := targetMode(dir, name, perm)
	if err != nil {
		return err
	}
	return replaceIn(dir, ".", name, data, mode)
}

// grantedPath validates a granted path and returns its real location.
func grantedPath(path string) (string, error) {
	if path == "" || !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return "", fmt.Errorf("%w: granted path must be absolute and contain no NUL bytes", ErrInvalidPath)
	}
	resolved, err := walk(path)
	if err != nil {
		return "", fmt.Errorf("resolve granted path: %w", err)
	}
	// A grant names a real location. A path that is not already real changed after it was authorized (a link was
	// swapped in), so it is refused instead of followed.
	if resolved != filepath.Clean(path) {
		return "", fmt.Errorf("%w: granted %s is no longer the real path %s", ErrInvalidPath, path, resolved)
	}
	return resolved, nil
}
