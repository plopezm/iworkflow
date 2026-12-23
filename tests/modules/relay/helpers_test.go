package relay_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// irelayBinary is the path of cmd/irelay built once for this package by TestMain. It is empty when the go toolchain is
// not on PATH, and the two-process tests skip then.
var irelayBinary string

// nodeStartTimeout bounds the wait for the startup block of a node. A node prints it once its port is bound.
const nodeStartTimeout time.Duration = 20 * time.Second

// nodeStopTimeout bounds the wait for a killed node process to be reaped.
const nodeStopTimeout time.Duration = 10 * time.Second

// TestMain builds cmd/irelay once into a scratch directory outside the worktree and removes it after the run. A build
// failure fails the package: only a missing go toolchain skips the two-process tests.
func TestMain(m *testing.M) {
	os.Exit(runPackage(m))
}

func runPackage(m *testing.M) int {
	if _, err := exec.LookPath("go"); err != nil {
		fmt.Fprintln(os.Stderr, "relay: go is not on PATH; the two-process tests are skipped")
		return m.Run()
	}
	scratch, err := os.MkdirTemp("", "irelay-build-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "relay: scratch directory: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	bin := filepath.Join(scratch, "irelay"+exeSuffix())
	root, err := moduleRoot()
	if err != nil {
		fmt.Fprintf(os.Stderr, "relay: module root: %v\n", err)
		return 1
	}
	build := exec.Command("go", "build", "-p", "2", "-o", bin, "./cmd/irelay") //nolint:gosec // fixed arguments, no user input
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "relay: build cmd/irelay: %v\n%s", err, out)
		return 1
	}
	irelayBinary = bin
	return m.Run()
}

// requireIrelay returns the built node binary, or skips the test when the go toolchain was unavailable.
func requireIrelay(t *testing.T) string {
	t.Helper()
	if irelayBinary == "" {
		t.Skip("go is not on PATH, so cmd/irelay could not be built")
	}
	return irelayBinary
}

// moduleRoot is the directory of go.mod, where ./cmd/irelay is built from.
func moduleRoot() (string, error) {
	out, err := exec.Command("go", "env", "GOMOD").Output() //nolint:gosec // fixed arguments
	if err != nil {
		return "", fmt.Errorf("go env GOMOD: %w", err)
	}
	gomod := strings.TrimSpace(string(out))
	if gomod == "" {
		return "", fmt.Errorf("no go.mod above the test package")
	}
	return filepath.Dir(gomod), nil
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// isolateGit points the test process at an empty git configuration and a temporary home, so no repository or
// credential of the user is read or changed. It also points IWF_HOME at a temporary folder.
func isolateGit(t *testing.T) string {
	t.Helper()
	home := realDir(t, t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("IWF_HOME", filepath.Join(home, "iwf"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "relay")
	t.Setenv("GIT_AUTHOR_EMAIL", "relay@localhost")
	t.Setenv("GIT_COMMITTER_NAME", "relay")
	t.Setenv("GIT_COMMITTER_EMAIL", "relay@localhost")
	return home
}

// childEnv is the environment of a node process: the path to run programs and a temporary home. Nothing else of the
// test process is passed on, so the node cannot read the user's configuration.
func childEnv(home string, path string) []string {
	env := []string{
		"PATH=" + path,
		"HOME=" + home,
		"TMPDIR=" + home,
		"GIT_CONFIG_GLOBAL=" + filepath.Join(home, "gitconfig"),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=relay",
		"GIT_AUTHOR_EMAIL=relay@localhost",
		"GIT_COMMITTER_NAME=relay",
		"GIT_COMMITTER_EMAIL=relay@localhost",
	}
	if runtime.GOOS == "windows" {
		env = append(env, "SYSTEMROOT="+os.Getenv("SYSTEMROOT"))
	}
	return env
}

// realDir resolves symlinks so paths compare equal on macOS, where the temporary folder is a link.
func realDir(t *testing.T, dir string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)
	return resolved
}

// freeAddress returns a loopback address with a free port. The node binds it right after, so the window is short.
func freeAddress(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := ln.Addr().String()
	require.NoError(t, ln.Close())
	return address
}

// newGitRepo creates a repository with a main branch and one commit, under a temporary folder.
func newGitRepo(t *testing.T) string {
	t.Helper()
	dir := realDir(t, t.TempDir())
	gitCmd(t, dir, "init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("hola\n"), 0o600))
	gitCmd(t, dir, "add", ".")
	gitCmd(t, dir, "commit", "-q", "-m", "init")
	return dir
}

// gitCmd runs git in dir with the isolated environment of the test process and returns its trimmed output.
func gitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:gosec // fixed git binary, arguments from the test
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return strings.TrimSpace(string(out))
}

// nodeOptions are the flags of one irelay process: the address it binds, its data folder (which keeps its identity),
// its one allowed root and the fingerprint of the only master it accepts.
type nodeOptions struct {
	Listen            string
	DataDir           string
	Root              string
	MasterFingerprint string
	Home              string
	// Path is the PATH of the node. Empty means the PATH of the test process; a test that needs exact agents passes its own.
	Path string
}

// nodeProcess is a running irelay binary. Its banner gives the address it serves on and the fingerprint the master pins.
type nodeProcess struct {
	t           *testing.T
	cmd         *exec.Cmd
	Address     string
	Fingerprint string
	exited      chan struct{}
	stderr      *syncBuffer
	stopOnce    sync.Once
}

// syncBuffer collects the stderr of a node; the reader goroutine and the test may touch it at once.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// startNode runs the irelay binary with the options and returns once its banner names the address and fingerprint. The
// process is killed when the test ends.
func startNode(t *testing.T, bin string, opt nodeOptions) *nodeProcess {
	t.Helper()
	cmd := exec.Command(bin, "--listen", opt.Listen, "--data-dir", opt.DataDir, "--name", "ana", //nolint:gosec // the test's own binary and flags
		"--root", opt.Root, "--master-fingerprint", opt.MasterFingerprint)
	pathEnv := opt.Path
	if pathEnv == "" {
		pathEnv = os.Getenv("PATH")
	}
	cmd.Env = childEnv(opt.Home, pathEnv)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	node := &nodeProcess{t: t, cmd: cmd, exited: make(chan struct{}), stderr: &syncBuffer{}}
	cmd.Stderr = node.stderr
	require.NoError(t, cmd.Start())

	banner := make(chan nodeProcessBanner, 1)
	go func() {
		var found nodeProcessBanner
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			switch {
			case strings.HasPrefix(line, "Listen:"):
				found.address = strings.TrimSpace(strings.TrimPrefix(line, "Listen:"))
			case strings.HasPrefix(line, "Fingerprint:"):
				found.fingerprint = strings.TrimSpace(strings.TrimPrefix(line, "Fingerprint:"))
			}
			if found.address != "" && found.fingerprint != "" {
				select {
				case banner <- found:
				default:
				}
			}
		}
		// The pipe is read to its end before Wait, as exec requires; Wait reaps the process.
		_ = cmd.Wait()
		close(node.exited)
	}()

	select {
	case got := <-banner:
		node.Address = got.address
		node.Fingerprint = got.fingerprint
	case <-node.exited:
		t.Fatalf("irelay exited before its banner: stderr:\n%s", node.stderr.String())
	case <-time.After(nodeStartTimeout):
		_ = cmd.Process.Kill()
		t.Fatalf("irelay did not print its banner in %s: stderr:\n%s", nodeStartTimeout, node.stderr.String())
	}
	t.Cleanup(func() {
		node.stop()
		if t.Failed() {
			t.Logf("irelay stderr:\n%s", node.stderr.String())
		}
	})
	return node
}

type nodeProcessBanner struct {
	address     string
	fingerprint string
}

// stop kills the node, as a crash or a power cut would, and waits until the process is gone. It is idempotent.
func (n *nodeProcess) stop() {
	n.stopOnce.Do(func() {
		if n.cmd.Process != nil {
			_ = n.cmd.Process.Kill()
		}
		select {
		case <-n.exited:
		case <-time.After(nodeStopTimeout):
			n.t.Errorf("irelay did not exit within %s after kill", nodeStopTimeout)
		}
	})
}

// readAllWithin reads r to its end and fails when that takes longer than timeout. The reader is closed on timeout so
// the goroutine ends.
func readAllWithin(t *testing.T, r io.ReadCloser, timeout time.Duration) []byte {
	t.Helper()
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		data, err := io.ReadAll(r)
		done <- result{data: data, err: err}
	}()
	select {
	case got := <-done:
		require.NoError(t, got.err)
		return got.data
	case <-time.After(timeout):
		_ = r.Close()
		t.Fatalf("the stream did not end within %s", timeout)
		return nil
	}
}

// contextWithin is a context that ends after d, for calls the node answers over the network.
func contextWithin(t *testing.T, d time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	t.Cleanup(cancel)
	return ctx
}
