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
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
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
)

// Engine implements outbound.LocalSearchEngine under one folder of the data folder.
type Engine struct {
	root     string
	python   string
	url      string
	checksum string
	client   *http.Client
	// startTimeout bounds the wait for the launched instance to answer.
	startTimeout time.Duration
}

var _ outbound.LocalSearchEngine = (*Engine)(nil)

// New builds the engine. root is the folder it owns, usually <data folder>/searxng.
func New(root string) *Engine {
	return &Engine{
		root: root, python: "python3", url: pinnedArchive, checksum: pinnedChecksum,
		client: &http.Client{Timeout: downloadTimeout}, startTimeout: time.Minute,
	}
}

func (e *Engine) dir() string       { return filepath.Join(e.root, pinnedCommit[:12]) }
func (e *Engine) sourceDir() string { return filepath.Join(e.dir(), "src") }
func (e *Engine) venvDir() string   { return filepath.Join(e.dir(), "venv") }
func (e *Engine) venvPython() string {
	return filepath.Join(e.venvDir(), "bin", "python")
}

// Install downloads the pinned source, checks it and installs its requirements in a venv. The marker is written last, so
// an interrupted installation is started over. It is redone when the system python changes, which breaks a venv.
func (e *Engine) Install(ctx context.Context) error {
	if runtime.GOOS == "windows" {
		return errors.New("the managed SearXNG does not run on Windows: save the address of an instance instead")
	}
	python, err := exec.LookPath(e.python)
	if err != nil {
		return fmt.Errorf("python3 is needed to install SearXNG: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	defer cancel()
	version, err := run(ctx, "", python, "--version")
	if err != nil {
		return err
	}
	marker := filepath.Join(e.dir(), markerFile)
	installed, readErr := os.ReadFile(marker)
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return fmt.Errorf("read the installation marker: %w", readErr)
	}
	if readErr == nil && string(installed) == version && e.venvReady() {
		return nil
	}
	// Whatever is there is partial, broken or belongs to another python or release.
	if err := e.removeOwn(); err != nil {
		return fmt.Errorf("remove the old installation: %w", err)
	}
	if err := os.MkdirAll(e.sourceDir(), 0o700); err != nil {
		return fmt.Errorf("create the installation folder: %w", err)
	}
	if err := e.fetchSource(ctx); err != nil {
		return err
	}
	if _, err := run(ctx, e.dir(), python, "-m", "venv", e.venvDir()); err != nil {
		return fmt.Errorf("create the virtual environment (is the python venv module installed?): %w", err)
	}
	requirements := filepath.Join(e.sourceDir(), "requirements.txt")
	if _, err := run(ctx, e.dir(), e.venvPython(), "-m", "pip", "install", "--disable-pip-version-check", "-q", "-r", requirements); err != nil {
		return fmt.Errorf("install the requirements: %w", err)
	}
	if err := os.WriteFile(marker, []byte(version), 0o600); err != nil {
		return fmt.Errorf("write the installation marker: %w", err)
	}
	return nil
}

// venvReady reports whether the venv still has a python to run. The marker outlives a venv that was deleted or whose python
// link is broken, so it is not enough on its own.
func (e *Engine) venvReady() bool {
	_, err := os.Stat(e.venvPython())
	return err == nil
}

// removeOwn removes this release's folder and the folders of older releases of ours, which are the ones holding the
// marker. Anything else under root is the user's and stays.
func (e *Engine) removeOwn() error {
	if err := os.RemoveAll(e.dir()); err != nil {
		return fmt.Errorf("remove %s: %w", e.dir(), err)
	}
	entries, err := os.ReadDir(e.root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", e.root, err)
	}
	current := filepath.Base(e.dir())
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == current {
			continue
		}
		folder := filepath.Join(e.root, entry.Name())
		if _, err := os.Stat(filepath.Join(folder, markerFile)); err != nil {
			continue
		}
		if err := os.RemoveAll(folder); err != nil {
			return fmt.Errorf("remove %s: %w", folder, err)
		}
	}
	return nil
}

// fetchSource downloads the archive, verifies its checksum and only then unpacks it.
func (e *Engine) fetchSource(ctx context.Context) (err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, e.url, nil)
	if err != nil {
		return fmt.Errorf("download SearXNG: %w", err)
	}
	response, err := e.client.Do(request)
	if err != nil {
		return fmt.Errorf("download SearXNG: %w", err)
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download SearXNG: status %d", response.StatusCode)
	}
	archive, err := os.CreateTemp(e.dir(), "source-*.tar.gz")
	if err != nil {
		return fmt.Errorf("download SearXNG: %w", err)
	}
	defer func() { err = errors.Join(err, archive.Close(), os.Remove(archive.Name())) }()
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(archive, sum), io.LimitReader(response.Body, maxArchiveBytes)); err != nil {
		return fmt.Errorf("download SearXNG: %w", err)
	}
	if got := hex.EncodeToString(sum.Sum(nil)); got != e.checksum {
		return fmt.Errorf("download SearXNG: checksum mismatch: got %s, want %s", got, e.checksum)
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("unpack SearXNG: %w", err)
	}
	if err := unpack(archive, e.sourceDir()); err != nil {
		return fmt.Errorf("unpack SearXNG: %w", err)
	}
	return nil
}

// unpack extracts the folders and regular files of the archive, dropping its top folder. os.Root keeps every path inside
// dest; links are skipped (the release has one, in its server templates, which is not needed to run).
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
		if !found {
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

// childEnv is the environment of python: what it needs to run and to reach the network, never the app's own settings or
// credentials.
func childEnv(extra ...string) []string {
	names := []string{
		"PATH", "HOME", "LANG", "LC_ALL", "TMPDIR", "SSL_CERT_FILE", "SSL_CERT_DIR", "PIP_INDEX_URL",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
	}
	env := make([]string, 0, len(names)+len(extra))
	for _, name := range names {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return append(env, extra...)
}

// run executes one installation command and returns its output; a failure carries the end of it.
func run(ctx context.Context, dir string, name string, args ...string) (string, error) {
	// Linux ends the child with the thread that started it (see isolate), so the thread is kept until the child is done.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	command := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed commands over paths the engine owns
	command.Dir = dir
	command.Env = childEnv()
	command.WaitDelay = 5 * time.Second
	isolate(command)
	command.Cancel = func() error { return kill(command) }
	output, err := command.CombinedOutput()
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

// secretKey is a fresh key for each launch: SearXNG refuses to start with its default one.
func secretKey() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate the secret key: %w", err)
	}
	return hex.EncodeToString(raw), nil
}
