package searxng

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// pythonRelease is one pinned python-build-standalone archive: the portable Python used when no system one is usable.
type pythonRelease struct {
	// version is what the interpreter reports, and what the install marker records.
	version  string
	url      string
	checksum string
	// maxArchive and maxUnpacked bound the download and the unpacked size (see unpackPython).
	maxArchive  int64
	maxUnpacked int64
}

const (
	// maxPythonArchiveBytes and maxPythonUnpackedBytes bound the portable Python. The pinned archives are 22 to 32 MB packed
	// and 61 to 92 MB unpacked (measured on the release), so the bounds leave room without letting a bad archive grow large.
	maxPythonArchiveBytes  = 64 << 20
	maxPythonUnpackedBytes = 256 << 20
	// tarSlack is what the tar headers and padding may add to the unpacked size, which counts file contents only.
	tarSlack = 16 << 20
)

// pythonReleaseBase is the folder of the python-build-standalone release the archives are pinned from.
const pythonReleaseBase = "https://github.com/astral-sh/python-build-standalone/releases/download/20261215/"

// portablePython returns the pinned portable Python for a platform, or nil when the release publishes none for it. Each
// archive is CPython 3.13.18 (install_only_stripped, not free-threaded), and its checksum is the release's own SHA256SUMS line.
func portablePython(goos string, goarch string) *pythonRelease {
	var triple, checksum string
	switch goos + "/" + goarch {
	case "linux/amd64":
		triple, checksum = "x86_64-unknown-linux-gnu", "ff74eb4cbfedf13968cb04545b4626bbcd1c05bf976f7dbaa625cb5143ef44b7"
	case "linux/arm64":
		triple, checksum = "aarch64-unknown-linux-gnu", "6ba18019c976442543df14609e3c8d32943a85dff417900cea3fc9290a61748d"
	case "darwin/amd64":
		triple, checksum = "x86_64-apple-darwin", "f42a1c210e73a27dcbecb5bafc0ef6733b5d9f2606c73fc714ecef3e3428cfc0"
	case "darwin/arm64":
		triple, checksum = "aarch64-apple-darwin", "d48c41b0e03bb060c3a87e18b00e4b1947671fb0286fa6c9066e1637f40c82c8"
	case "windows/amd64":
		triple, checksum = "x86_64-pc-windows-msvc", "8eeb270d51cc9cd544cb6c314719f170b251859b61016ec7915494d016ef5932"
	default:
		return nil
	}
	return &pythonRelease{
		version:     "Python 3.13.18",
		url:         pythonReleaseBase + "cpython-3.13.18%2B20261215-" + triple + "-install_only_stripped.tar.gz",
		checksum:    checksum,
		maxArchive:  maxPythonArchiveBytes,
		maxUnpacked: maxPythonUnpackedBytes,
	}
}

// portablePythonPath is the interpreter of an unpacked portable Python: python.exe at the top on Windows, bin/python3 elsewhere.
func portablePythonPath(goos string, folder string) string {
	if goos == "windows" {
		return filepath.Join(folder, "python", "python.exe")
	}
	return filepath.Join(folder, "python", "bin", "python3")
}

// unpackPython extracts a python-build-standalone archive into dest, dropping its top folder. Unlike the SearXNG archive it
// keeps the links the interpreter needs (python3 is a link to python3.13) and the executable bits of its files. Nothing may
// leave dest: a link is kept only when its target is a relative path inside dest, and neither its folder nor its target is
// reached through another link, so the path checked is the path the system follows. Hard links, devices and other kinds of
// entry are refused. The regular files are bounded by maxUnpacked, and the whole stream by maxUnpacked plus the headers.
// os.Root keeps every write inside dest, even through a link.
func unpackPython(archive io.Reader, dest string, maxUnpacked int64) (err error) {
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return fmt.Errorf("create the folder: %w", err)
	}
	compressed, err := gzip.NewReader(archive)
	if err != nil {
		return fmt.Errorf("read the archive: %w", err)
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return fmt.Errorf("open the folder: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	reader := tar.NewReader(&boundedReader{reader: compressed, left: maxUnpacked + tarSlack})
	var total int64
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the archive: %w", err)
		}
		_, name, found := strings.Cut(path.Clean(header.Name), "/")
		if !found || name == "" || name == "." {
			continue
		}
		if name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("entry %s leaves the folder", header.Name)
		}
		switch header.Typeflag {
		case tar.TypeXGlobalHeader:
			continue
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o700); err != nil {
				return fmt.Errorf("create %s: %w", name, err)
			}
		case tar.TypeReg:
			// Compared without adding: total never exceeds maxUnpacked, so the difference cannot overflow.
			if header.Size < 0 || header.Size > maxUnpacked-total {
				return fmt.Errorf("the unpacked size is larger than %d bytes", maxUnpacked)
			}
			total += header.Size
			if err := writeEntry(root, name, header.FileInfo().Mode().Perm()&0o755|0o600, reader); err != nil {
				return fmt.Errorf("write %s: %w", name, err)
			}
		case tar.TypeSymlink:
			if err := linkInside(root, name, header.Linkname); err != nil {
				return fmt.Errorf("link %s: %w", name, err)
			}
			if err := root.MkdirAll(path.Dir(name), 0o700); err != nil {
				return fmt.Errorf("create %s: %w", path.Dir(name), err)
			}
			if err := root.Symlink(header.Linkname, name); err != nil {
				return fmt.Errorf("link %s: %w", name, err)
			}
		case tar.TypeLink:
			return fmt.Errorf("entry %s is a hard link, which is refused", header.Name)
		default:
			return fmt.Errorf("entry %s is not a file, a folder or a link", header.Name)
		}
	}
}

// linkInside refuses a link unless its target is a relative path that stays inside the folder, and neither the link's folder
// nor the target is reached through another link. Only leading ".." components may climb: a ".." after a name would be
// collapsed here, but the system follows it through the link that name is, so "sub/up/.." could leave the folder.
func linkInside(root *os.Root, name string, target string) error {
	if target == "" || path.IsAbs(target) || filepath.IsAbs(target) || filepath.VolumeName(target) != "" {
		return errors.New("its target is not a relative path")
	}
	leading := true
	for _, part := range strings.Split(target, "/") {
		switch part {
		case "..":
			if !leading {
				return errors.New("its target climbs after a name")
			}
		case ".", "":
		default:
			leading = false
		}
	}
	resolved := path.Join(path.Dir(name), target)
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return errors.New("its target leaves the folder")
	}
	for _, step := range append(prefixes(path.Dir(name)), prefixes(resolved)...) {
		info, err := root.Lstat(step)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("check %s: %w", step, err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return errors.New("its path goes through another link")
		}
	}
	return nil
}

// prefixes returns each folder above p, then p itself: a/b/c gives a, a/b and a/b/c.
func prefixes(p string) []string {
	if p == "." {
		return nil
	}
	var out []string
	for i := range len(p) {
		if p[i] == '/' {
			out = append(out, p[:i])
		}
	}
	return append(out, p)
}

// writeEntry writes one regular file of an archive with its mode, creating its folder first. It never replaces a name that
// exists, a link included: an earlier entry is not overwritten, and a link is not written through.
func writeEntry(root *os.Root, name string, mode fs.FileMode, content io.Reader) (err error) {
	if err := root.MkdirAll(path.Dir(name), 0o700); err != nil {
		return err //nolint:wrapcheck // The caller names the file.
	}
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err //nolint:wrapcheck // The caller names the file.
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	_, err = io.Copy(file, content)
	return err //nolint:wrapcheck // The caller names the file.
}

// boundedReader fails once more than left bytes have been read through it, so a stream that never ends is refused.
type boundedReader struct {
	reader io.Reader
	left   int64
}

func (b *boundedReader) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	b.left -= int64(n)
	if b.left < 0 {
		return 0, errors.New("the archive is larger than its bound")
	}
	return n, err //nolint:wrapcheck // The reader is the archive's.
}

// fetchPython downloads the portable Python, checks it and unpacks it into the installation folder. Its interpreter must then
// report the version it was pinned to.
func (e *Engine) fetchPython(ctx context.Context, inst install) error {
	release := inst.portable
	if cause, broken := e.brokenBefore(inst); broken {
		return fmt.Errorf("%s (it could not be executed on an earlier attempt for this release, so it is not downloaded again; delete %s to retry; the original error: %s)",
			portableNotStarted, e.portableFailedPath(), cause)
	}
	err := e.fetchVerified(ctx, "Python", release.url, release.checksum, release.maxArchive, inst.folder, func(archive io.Reader) error {
		return unpackPython(archive, filepath.Join(inst.folder, "python"), release.maxUnpacked)
	})
	if err != nil {
		return err
	}
	output, err := run(ctx, inst.folder, inst.python, "--version")
	if err != nil {
		// Only a release that cannot be executed on this system (no loader, or not an executable at all) is remembered, so the
		// next attempt does not download it again. A start that may pass later, a run that exits with an error, a timeout or a
		// cancel says nothing about the release.
		if ctx.Err() == nil && cannotExecute(err) {
			if rememberErr := e.rememberBroken(inst, err); rememberErr != nil {
				slog.Warn("searxng: the portable Python that does not start was not recorded", "error", rememberErr)
			}
		}
		return fmt.Errorf("%s: %w", portableNotStarted, err)
	}
	if output != release.version {
		return fmt.Errorf("the portable Python reports %q, want %q", output, release.version)
	}
	return nil
}

// portableNotStarted is what the install needs when the portable Python cannot run on this system (as on musl, whose glibc
// loader is missing).
const portableNotStarted = "install SearXNG: Python 3.10 or newer with venv is needed; the portable Python does not start on this system"

// portableFailedFile is the marker, under the root, of a portable Python that did not start. It names the installation folder
// of that release, which carries its archive's checksum, so another release is tried again.
const portableFailedFile = "portable-python-failed"

// cannotExecute reports whether a start failed for good: the loader or the file is missing (ENOENT), or it is not an executable
// (ENOEXEC). Any other start failure may pass later, so it is not remembered.
func cannotExecute(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOEXEC)
}

// portableFailedPath is the marker of a portable Python that could not be executed.
func (e *Engine) portableFailedPath() string { return filepath.Join(e.root, portableFailedFile) }

// brokenBefore returns the original start error recorded for the portable Python of inst, when it could not be executed on an
// earlier attempt for this same release.
func (e *Engine) brokenBefore(inst install) (string, bool) {
	content, err := os.ReadFile(e.portableFailedPath())
	first, rest, _ := strings.Cut(string(content), "\n")
	return rest, err == nil && first == filepath.Base(inst.folder)
}

// rememberBroken records that the portable Python of inst could not be executed, with the error that said so.
func (e *Engine) rememberBroken(inst install, cause error) error {
	if err := os.WriteFile(e.portableFailedPath(), []byte(filepath.Base(inst.folder)+"\n"+cause.Error()), 0o600); err != nil {
		return fmt.Errorf("record the failed portable Python: %w", err)
	}
	return nil
}
