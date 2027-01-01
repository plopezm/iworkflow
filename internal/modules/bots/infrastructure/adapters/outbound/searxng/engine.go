// Package searxng installs and runs the SearXNG instance the app manages for its bots.
package searxng

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// The pinned release. SearXNG publishes no versions, so a commit is pinned with the checksum of its source archive.
const (
	pinnedCommit   = "34c191342322802232b0769e07c3bf5c48e22a93"
	pinnedChecksum = "dc54a3f34ab98f4a37ee3629fcd30920855f160257155ffa691930d9fe7fc5da"
	pinnedArchive  = "https://github.com/searxng/searxng/archive/" + pinnedCommit + ".tar.gz"
)

const (
	downloadTimeout = 5 * time.Minute
	installTimeout  = 15 * time.Minute
	// maxArchiveBytes and maxUnpackedBytes bound what is read; the pinned release is about 7 MB packed and 23 MB unpacked.
	maxArchiveBytes  = 64 << 20
	maxUnpackedBytes = 256 << 20
	markerFile       = ".installed"
	// versionFile is the module, under searx/, that holds the version SearXNG reports (see writeVersion).
	versionFile = "version_frozen.py"
	// windowsUnsafe are the characters a Windows file name cannot hold. The release ships a few server templates with them
	// under utils/templates; the app never runs those, so they are left out on every OS, which keeps installs alike.
	windowsUnsafe = `<>:"|?*`
)

// Engine implements outbound.LocalSearchEngine under one folder of the data folder.
type Engine struct {
	root string
	// pythons are the commands that may run the install, in order of preference.
	pythons  []string
	url      string
	checksum string
	// portable is the portable Python used when no system python is usable; nil where the release publishes none.
	portable *pythonRelease
	client   *http.Client
	// startTimeout bounds the wait for the launched instance to answer.
	startTimeout time.Duration
}

var _ outbound.LocalSearchEngine = (*Engine)(nil)

// New builds the engine. root is the folder it owns, usually <data folder>/searxng.
func New(root string) *Engine {
	return &Engine{
		root: root, pythons: pythonCandidates(runtime.GOOS), url: pinnedArchive, checksum: pinnedChecksum,
		portable: portablePython(runtime.GOOS, runtime.GOARCH), client: &http.Client{Timeout: downloadTimeout}, startTimeout: time.Minute,
	}
}

// pythonCandidates are the commands tried to find a python, in order of preference: those that run and are 3.10 or newer are
// used, the first that installs winning. Windows has no python3 by default: it has python or the py launcher, and a python3
// that is only the Store alias, which fails to run and is skipped. The versioned names find a newer python when python3 is
// older than SearXNG needs or cannot install it.
func pythonCandidates(goos string) []string {
	if goos == "windows" {
		return []string{"python3", "python", "py"}
	}
	return []string{"python3", "python3.14", "python3.13", "python3.12", "python3.11", "python3.10"}
}

// minPython is the oldest python SearXNG's requirements install on (its setup.py asks for 3.10 or newer).
var minPython = [2]int{3, 10}

var pythonVersion = regexp.MustCompile(`^Python (\d+)\.(\d+)`)

// pythonCandidate is a python that runs and is new enough.
type pythonCandidate struct {
	path    string
	version string
}

// venvPythonPath is the python inside a venv: Scripts on Windows, bin elsewhere.
func venvPythonPath(goos string, venv string) string {
	if goos == "windows" {
		return filepath.Join(venv, "Scripts", "python.exe")
	}
	return filepath.Join(venv, "bin", "python")
}

// install is one installation: its folder, the python that made it and that python's version.
type install struct {
	folder  string
	python  string
	version string
	// portable is set for an installation that unpacks its own Python (see build).
	portable *pythonRelease
}

func (i install) sourceDir() string  { return filepath.Join(i.folder, "src") }
func (i install) venvDir() string    { return filepath.Join(i.folder, "venv") }
func (i install) venvPython() string { return venvPythonPath(runtime.GOOS, i.venvDir()) }
func (i install) marker() string     { return filepath.Join(i.folder, markerFile) }

// ready reports whether the installation finished: its marker names this python, and its venv still has a python to run and
// its source still has the version module. The marker outlives a venv that was deleted or whose python link is broken, so it
// is not enough on its own; an installation without the version module is rebuilt.
func (i install) ready() bool {
	installed, err := os.ReadFile(i.marker())
	if err != nil || string(installed) != i.version {
		return false
	}
	for _, path := range []string{i.venvPython(), filepath.Join(i.sourceDir(), "searx", versionFile)} {
		if _, err := os.Stat(path); err != nil {
			return false
		}
	}
	return true
}

// locate returns the installation that is ready, of the pythons in order of preference, or else the one the preferred
// python would build. A folder is named after the release, the lock and the python version, so another python or another
// lock is another folder, and a working installation is never rebuilt in place.
func (e *Engine) locate(ctx context.Context) (install, error) {
	installs, err := e.installs(ctx)
	if err != nil {
		return install{}, err
	}
	for _, inst := range installs {
		if inst.ready() {
			return inst, nil
		}
	}
	return installs[0], nil
}

// installs are the installations in order of preference: the usable system pythons, then the portable Python when the release
// publishes one for this platform. It is never empty without an error.
func (e *Engine) installs(ctx context.Context) ([]install, error) {
	installs, _, err := e.installsWithSkipped(ctx)
	return installs, err
}

// installsWithSkipped is installs, and also the reasons the skipped system candidates were not used.
func (e *Engine) installsWithSkipped(ctx context.Context) ([]install, []string, error) {
	pythons, skipped, err := e.probePythons(ctx)
	var none noPythonError
	if err != nil && !errors.As(err, &none) {
		return nil, nil, err
	}
	installs := make([]install, 0, len(pythons)+1)
	for _, python := range pythons {
		installs = append(installs, install{folder: e.installFolder(python.version), python: python.path, version: python.version})
	}
	if e.portable != nil {
		folder := e.installFolder(e.portable.version, "portable", e.portable.checksum)
		installs = append(installs, install{folder: folder, python: portablePythonPath(runtime.GOOS, folder), version: e.portable.version, portable: e.portable})
	}
	if len(installs) == 0 {
		return nil, skipped, fmt.Errorf("install SearXNG: Python 3.10 or newer with venv is needed (no portable Python for %s/%s): %w", runtime.GOOS, runtime.GOARCH, err)
	}
	return installs, skipped, nil
}

// installFolder names an installation by the pinned release and by everything it is built from (the python, or the portable
// archive, and the lock), so another python, archive or lock is another folder and a working installation is never rebuilt.
func (e *Engine) installFolder(parts ...string) string {
	sum := sha256.New()
	for _, part := range append([]string{pinnedCommit, pinnedChecksum, string(requirementsLock)}, parts...) {
		_, _ = sum.Write([]byte(part)) // A hash never fails to write.
		_, _ = sum.Write([]byte{0})
	}
	return filepath.Join(e.root, pinnedCommit[:12]+"-"+hex.EncodeToString(sum.Sum(nil))[:12])
}

// findPythons returns the candidates that run and are 3.10 or newer, in order (see probePythons).
func (e *Engine) findPythons(ctx context.Context) ([]pythonCandidate, error) {
	usable, _, err := e.probePythons(ctx)
	return usable, err
}

// probePythons returns the candidates that run and are 3.10 or newer, in order. A candidate that is missing, fails to run,
// reports no version or is too old is skipped, and the reasons are returned with the usable ones (and as the error when none
// is usable).
func (e *Engine) probePythons(ctx context.Context) ([]pythonCandidate, []string, error) {
	var usable []pythonCandidate
	var problems []string
	seen := map[string]bool{}
	for _, name := range e.pythons {
		// A cancelled or expired context is the reason for finding nothing, not a missing python.
		if err := ctx.Err(); err != nil {
			return nil, nil, fmt.Errorf("find a python: %w", err)
		}
		path, err := exec.LookPath(name)
		if err != nil {
			problems = append(problems, name+" is not installed")
			continue
		}
		output, err := run(ctx, "", path, "--version")
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, nil, fmt.Errorf("find a python: %w", ctxErr)
			}
			problems = append(problems, name+" does not run")
			continue
		}
		match := pythonVersion.FindStringSubmatch(output)
		if match == nil {
			problems = append(problems, name+" reports "+strconv.Quote(output))
			continue
		}
		major, errMajor := strconv.Atoi(match[1])
		minor, errMinor := strconv.Atoi(match[2])
		if errMajor != nil || errMinor != nil {
			problems = append(problems, name+" reports "+strconv.Quote(output))
			continue
		}
		if major < minPython[0] || (major == minPython[0] && minor < minPython[1]) {
			problems = append(problems, output+" at "+path+" is too old")
			continue
		}
		// Names of one interpreter (python3 and python3.14, say) are one choice: the first one is kept. Another interpreter
		// with the same version stays, as it may have the venv or pip support the first one lacks.
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			real = path
		}
		if seen[real] {
			continue
		}
		seen[real] = true
		usable = append(usable, pythonCandidate{path: path, version: output})
	}
	if len(usable) == 0 {
		return nil, problems, noPythonError{problems: problems}
	}
	return usable, problems, nil
}

// noPythonError means no system python is usable; its text says why each candidate was skipped.
type noPythonError struct{ problems []string }

func (e noPythonError) Error() string { return strings.Join(e.problems, "; ") }

// errVenv marks a build whose venv could not be created: the system python is then not usable here, and the portable one is tried.
var errVenv = errors.New("create the virtual environment")

// Install downloads the pinned source, checks it and installs its hashed requirements in a venv. The marker is written last,
// so an interrupted installation is started over. A working installation of another release or python stays until this one
// has been installed.
//
// The portable Python is the fallback: it is tried when no system python is usable, or when a system python cannot make its
// venv. A python that installs the requirements badly is not a reason to download another one; the next system python is tried.
func (e *Engine) Install(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()
	installs, skipped, err := e.installsWithSkipped(ctx)
	if err != nil {
		return err
	}
	for _, inst := range installs {
		if inst.ready() {
			e.cleanup(inst)
			return nil
		}
	}
	systems := 0
	for _, inst := range installs {
		if inst.portable == nil {
			systems++
		}
	}
	// A python can run and still be unable to install (no venv module, no wheel for it), so the next one is tried.
	var failures []error
	venvFailed := false
	for _, inst := range installs {
		if inst.portable != nil && systems > 0 && !venvFailed {
			continue
		}
		err := e.build(ctx, inst)
		if err == nil {
			e.cleanup(inst)
			return nil
		}
		failures = append(failures, fmt.Errorf("with %s: %w", inst.version, err))
		if errors.Is(err, errVenv) {
			venvFailed = true
		}
		if ctx.Err() != nil {
			break
		}
	}
	// The fallback may fail for another reason than the candidates that were skipped, so those reasons stay in the error.
	if len(failures) > 0 && len(skipped) > 0 {
		failures = append(failures, fmt.Errorf("other pythons were not usable: %s", strings.Join(skipped, "; ")))
	}
	return errors.Join(failures...)
}

// build makes the installation in its own folder. A folder that is not ready is partial or broken, so it is started over;
// a failed build removes its partial folder and leaves the other installations alone.
func (e *Engine) build(ctx context.Context, inst install) (err error) {
	if err := os.RemoveAll(inst.folder); err != nil {
		return fmt.Errorf("remove the broken installation: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(inst.folder))
		}
	}()
	if err := os.MkdirAll(inst.sourceDir(), 0o700); err != nil {
		return fmt.Errorf("create the installation folder: %w", err)
	}
	if inst.portable != nil {
		if err := e.fetchPython(ctx, inst); err != nil {
			return err
		}
	}
	if err := e.fetchSource(ctx, inst); err != nil {
		return err
	}
	if err := writeVersion(inst.sourceDir()); err != nil {
		return err
	}
	script, err := writeWatchdog(inst.folder)
	if err != nil {
		return err
	}
	// The venv and pip run under the watchdog: a kill of the app ends their whole tree, ensurepip and pip included.
	if _, err := run(ctx, inst.folder, inst.python, watchedArgs(script, "venv", inst.venvDir())...); err != nil {
		return fmt.Errorf("%w (is the python venv module installed?): %w", errVenv, err)
	}
	lock := filepath.Join(inst.folder, lockFile)
	if err := os.WriteFile(lock, requirementsLock, 0o600); err != nil {
		return fmt.Errorf("write the requirements lock: %w", err)
	}
	// --require-hashes refuses anything that is not in the lock.
	pip := watchedArgs(script, "pip", "install", "--disable-pip-version-check", "--cache-dir", e.pipCache(), "-q", "--require-hashes", "-r", lock)
	if _, err := run(ctx, inst.folder, inst.venvPython(), pip...); err != nil {
		return fmt.Errorf("install the requirements: %w", err)
	}
	if err := os.WriteFile(inst.marker(), []byte(inst.version), 0o600); err != nil {
		return fmt.Errorf("write the installation marker: %w", err)
	}
	if err := os.RemoveAll(e.pipCache()); err != nil {
		slog.Warn("searxng: the pip cache was not removed", "folder", e.pipCache(), "error", err)
	}
	return nil
}

// pipCache is pip's cache for the requirements. It lives in the root, beside the installations, so a retry after a failed
// install reuses the downloads; it is not an installation (its name is not one and it has no marker), and cleanup keeps it.
func (e *Engine) pipCache() string { return filepath.Join(e.root, "pip-cache") }

// cleanup removes the other installations once inst is ready. inst works either way, so a failure is logged and not returned;
// the next install removes what is left.
func (e *Engine) cleanup(inst install) {
	if err := e.removeOthers(inst); err != nil {
		slog.Warn("searxng: an older installation was not removed", "error", err)
	}
}

// folderName is the name of an installation folder: the first 12 hex digits of the pinned commit, then of a hash.
var folderName = regexp.MustCompile(`^[0-9a-f]{12}-[0-9a-f]{12}$`)

// removeOthers removes the installations of other releases and pythons, and the builds killed before their marker.
// Only folders holding our marker, or named like ours and holding our files, are removed; anything else under root is the
// user's and stays. A build killed before its marker that is too recent to tell from a running one is kept and logged: a
// later start removes it once it is old enough.
func (e *Engine) removeOthers(inst install) error {
	entries, err := os.ReadDir(e.root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", e.root, err)
	}
	for _, entry := range entries {
		folder := filepath.Join(e.root, entry.Name())
		if !entry.IsDir() || folder == inst.folder {
			continue
		}
		if !marked(folder) {
			if !interrupted(folder, entry.Name()) {
				continue
			}
			info, err := os.Lstat(folder)
			if err != nil {
				continue
			}
			if time.Since(info.ModTime()) < installTimeout {
				slog.Info("searxng: an unfinished build is too recent to remove; a later start removes it", "folder", folder)
				continue
			}
		}
		if err := os.RemoveAll(folder); err != nil {
			return fmt.Errorf("remove %s: %w", folder, err)
		}
	}
	return nil
}

// marked reports whether folder holds the marker of a finished installation.
func marked(folder string) bool {
	_, err := os.Stat(filepath.Join(folder, markerFile))
	return err == nil
}

// interrupted reports whether an unmarked folder is a build killed before its marker: it is named like ours and holds one of
// our files. Its age is checked by the caller, since another app may share the root and be building a young folder now.
// Links are not followed, and anything else is never matched.
func interrupted(folder string, name string) bool {
	if !folderName.MatchString(name) {
		return false
	}
	for _, ours := range []string{watchdogFile, lockFile, "src", "python"} {
		if _, err := os.Lstat(filepath.Join(folder, ours)); err == nil {
			return true
		}
	}
	return false
}

// versionTemplate is searx/version_frozen.py for the pinned release. SearXNG reads its version from it, so it never runs git:
// the source is not a checkout, and a machine without git (common on Windows) would fail at import.
const versionTemplate = `# Written by iWorkflow for the pinned release: SearXNG reads its version from here, not from git.
VERSION_STRING = "1.0.0+%[1]s"
VERSION_TAG = "1.0.0+%[1]s"
DOCKER_TAG = "1.0.0-%[1]s"
GIT_URL = "https://github.com/searxng/searxng"
GIT_BRANCH = "%[2]s"
`

// writeVersion writes the version module of the pinned release into the unpacked source.
func writeVersion(source string) error {
	content := fmt.Appendf(nil, versionTemplate, pinnedCommit[:12], pinnedCommit)
	if err := os.WriteFile(filepath.Join(source, "searx", versionFile), content, 0o600); err != nil {
		return fmt.Errorf("write the version: %w", err)
	}
	return nil
}

// fetchSource downloads the archive, verifies its checksum and only then unpacks it.
func (e *Engine) fetchSource(ctx context.Context, inst install) error {
	return e.fetchVerified(ctx, "SearXNG", e.url, e.checksum, maxArchiveBytes, inst.folder, func(archive io.Reader) error {
		return unpack(archive, inst.sourceDir())
	})
}

// fetchVerified downloads url into folder, checks its SHA-256 and hands the verified archive to extract. A download larger than
// maxBytes is refused while it is read. what names the download in the errors.
func (e *Engine) fetchVerified(ctx context.Context, what string, url string, checksum string, maxBytes int64, folder string, extract func(io.Reader) error) (err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("download %s: %w", what, err)
	}
	response, err := e.client.Do(request)
	if err != nil {
		return fmt.Errorf("download %s: %w", what, err)
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: status %d", what, response.StatusCode)
	}
	archive, err := os.CreateTemp(folder, "download-*")
	if err != nil {
		return fmt.Errorf("download %s: %w", what, err)
	}
	defer func() { err = errors.Join(err, archive.Close(), os.Remove(archive.Name())) }()
	sum := sha256.New()
	written, err := io.Copy(io.MultiWriter(archive, sum), io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		return fmt.Errorf("download %s: %w", what, err)
	}
	if written > maxBytes {
		return fmt.Errorf("download %s: larger than %d bytes", what, maxBytes)
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != checksum {
		return fmt.Errorf("download %s: checksum mismatch: got %s, want %s", what, got, checksum)
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("unpack %s: %w", what, err)
	}
	if err := extract(archive); err != nil {
		return fmt.Errorf("unpack %s: %w", what, err)
	}
	return nil
}

// unpack extracts the folders and regular files of the archive, dropping its top folder. os.Root keeps every path inside
// dest; links are skipped (the release has one, in its server templates, which is not needed to run), and so are names
// that a Windows file system cannot hold.
func unpack(archive io.Reader, dest string) (err error) {
	compressed, err := gzip.NewReader(archive)
	if err != nil {
		return fmt.Errorf("read the archive: %w", err)
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return fmt.Errorf("open the folder: %w", err)
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	reader := tar.NewReader(io.LimitReader(compressed, maxUnpackedBytes))
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the archive: %w", err)
		}
		_, name, found := strings.Cut(path.Clean(header.Name), "/")
		if !found || strings.ContainsAny(name, windowsUnsafe) {
			continue
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o700); err != nil {
				return fmt.Errorf("create %s: %w", name, err)
			}
		case tar.TypeReg:
			if err := writeFile(root, name, reader); err != nil {
				return fmt.Errorf("write %s: %w", name, err)
			}
		}
	}
}

func writeFile(root *os.Root, name string, content io.Reader) (err error) {
	if err := root.MkdirAll(path.Dir(name), 0o700); err != nil {
		return err //nolint:wrapcheck // The caller names the file.
	}
	file, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err //nolint:wrapcheck // The caller names the file.
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	_, err = io.Copy(file, content)
	return err //nolint:wrapcheck // The caller names the file.
}

// childEnv is the environment of python: what it needs to run and to reach the network, and on Windows what the system
// libraries read from the environment. Never the app's own settings or credentials.
func childEnv(extra ...string) []string {
	names := []string{
		"PATH", "HOME", "LANG", "LC_ALL", "TMPDIR", "SSL_CERT_FILE", "SSL_CERT_DIR", "PIP_INDEX_URL",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
		"SystemRoot", "TEMP", "TMP", "APPDATA", "LOCALAPPDATA", "USERPROFILE", "PATHEXT", "ComSpec",
	}
	env := make([]string, 0, len(names)+len(extra))
	for _, name := range names {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return append(env, extra...)
}

// run executes one command and returns its output; a failure carries the end of it. Its stdin is a pipe the app holds until
// the command exits: a command run under the watchdog reads it and ends with the app (see watchdog.py).
func run(ctx context.Context, dir string, name string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed commands over paths the engine owns
	command.Dir = dir
	command.Env = childEnv()
	command.WaitDelay = 5 * time.Second
	isolate(command)
	command.Cancel = func() error { return kill(command) } //nolint:contextcheck // Cancel runs once ctx is done, so the kill cannot depend on it.
	stdin, err := command.StdinPipe()
	if err != nil {
		return "", fmt.Errorf("run %s: %w", filepath.Base(name), err)
	}
	output, err := command.CombinedOutput()
	_ = stdin.Close() // The child has exited and Wait closed the pipe already; closing it again is harmless.
	if err != nil {
		return "", fmt.Errorf("run %s: %w: %s", filepath.Base(name), err, tail(output))
	}
	return strings.TrimSpace(string(output)), nil
}

// tail keeps the last part of a command's output, on one line.
func tail(output []byte) string {
	const max = 300
	text := []rune(strings.Join(strings.Fields(strings.ToValidUTF8(string(output), "")), " "))
	if len(text) > max {
		text = text[len(text)-max:]
	}
	return string(text)
}

// randomToken is a fresh hex token: the secret key SearXNG refuses to run without, and the name each launch answers with.
func randomToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate a token: %w", err)
	}
	return hex.EncodeToString(raw), nil
}
