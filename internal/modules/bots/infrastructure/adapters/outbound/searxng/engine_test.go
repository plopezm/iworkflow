//go:build unix

package searxng

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHelperWebapp is not a test: it is the webapp the fake python runs. It answers /config with the instance name of its
// settings, as SearXNG does, or with another name when the test makes it a foreign listener.
func TestHelperWebapp(t *testing.T) {
	settings := os.Getenv("SEARXNG_SETTINGS_PATH")
	if settings == "" {
		return
	}
	content, err := os.ReadFile(settings)
	require.NoError(t, err)
	port := regexp.MustCompile(`port: (\d+)`).FindSubmatch(content)[1]
	name := string(regexp.MustCompile(`instance_name: "([^"]+)"`).FindSubmatch(content)[1])
	if os.Getenv("IWF_TEST_FOREIGN") != "" {
		name = "someone-else"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/config", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"instance_name":%q}`, name)
	})
	server := &http.Server{Addr: "127.0.0.1:" + string(port), Handler: mux, ReadHeaderTimeout: time.Second}
	require.NoError(t, server.ListenAndServe())
}

// fakePython writes a python that logs its calls, answers --version with the version file, creates venvs by copying
// itself, fails the venv while the fail-venv file says yes, fails pip while the fail-pip file says yes, and runs webapp as
// the searx.webapp module.
func fakePython(t *testing.T, dir string, webapp string) string {
	t.Helper()
	python := filepath.Join(dir, "python3")
	for name, content := range map[string]string{"version": "Python 3.99.0\n", "fail-pip": "no", "fail-venv": "no"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	script := fmt.Sprintf(`#!/bin/sh
echo "$*" >> %[1]q
case "$1" in
--version)
	cat %[2]q
	;;
*watchdog.py)
	case "$4" in
	venv)
		if [ "$(cat %[6]q)" = yes ]; then
			echo "venv failed" >&2
			exit 1
		fi
		mkdir -p "$5/bin" && cp %[3]q "$5/bin/python"
		;;
	pip)
		if [ "$(cat %[4]q)" = yes ]; then
			echo "pip failed" >&2
			exit 1
		fi
		;;
	searx.webapp)
		%[5]s
		;;
	esac
	;;
esac
`, filepath.Join(dir, "calls"), filepath.Join(dir, "version"), python, filepath.Join(dir, "fail-pip"), webapp, filepath.Join(dir, "fail-venv"))
	require.NoError(t, os.WriteFile(python, []byte(script), 0o700))
	return python
}

func archive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(compressed)
	for name, content := range files {
		require.NoError(t, writer.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(content))}))
		_, err := writer.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	require.NoError(t, compressed.Close())
	return buffer.Bytes()
}

// rig is an engine over a fake python, a local archive server, and the folder holding the fake's files.
type rig struct {
	*Engine
	dir    string
	python string
}

// testEngine builds an engine over a fake python and a local archive server.
func testEngine(t *testing.T, webapp string, files map[string]string) rig {
	t.Helper()
	dir := t.TempDir()
	python := fakePython(t, dir, webapp)
	content := archive(t, files)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(content) }))
	t.Cleanup(server.Close)
	sum := sha256.Sum256(content)
	engine := New(filepath.Join(t.TempDir(), "searxng"))
	engine.pythons, engine.url, engine.checksum = []string{python}, server.URL, hex.EncodeToString(sum[:])
	// The portable Python is off unless a test turns it on: no test reaches the release server by accident.
	engine.portable = nil
	engine.startTimeout = 10 * time.Second
	return rig{Engine: engine, dir: dir, python: python}
}

// install is where the engine keeps the installation for the fake python's current version.
func (r rig) install(t *testing.T) install {
	t.Helper()
	inst, err := r.locate(context.Background())
	require.NoError(t, err)
	return inst
}

// callLines returns the calls the fake python received, one per line.
func (r rig) callLines(t *testing.T) []string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(r.dir, "calls"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	require.NoError(t, err)
	return strings.Split(strings.TrimSpace(string(content)), "\n")
}

func (r rig) callCount(t *testing.T, fragment string) int {
	t.Helper()
	count := 0
	for _, line := range r.callLines(t) {
		if strings.Contains(line, fragment) {
			count++
		}
	}
	return count
}

func (r rig) setVersion(t *testing.T, version string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, "version"), []byte(version+"\n"), 0o600))
}

func (r rig) setPipFails(t *testing.T, fails bool) {
	t.Helper()
	answer := "no"
	if fails {
		answer = "yes"
	}
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, "fail-pip"), []byte(answer), 0o600))
}

// serveWebapp is the command the fake python runs as searx.webapp: the test binary as a webapp, optionally as a foreign listener.
func serveWebapp(t *testing.T, foreign bool) string {
	t.Helper()
	binary, err := os.Executable()
	require.NoError(t, err)
	env := ""
	if foreign {
		env = "IWF_TEST_FOREIGN=1 "
	}
	return fmt.Sprintf("%sexec %q -test.run='^TestHelperWebapp$'", env, binary)
}

var release = map[string]string{"searxng-abc/requirements.txt": "flask\n", "searxng-abc/searx/webapp.py": "x"}

func TestInstallOnce(t *testing.T) {
	r := testEngine(t, "true", release)
	require.NoError(t, r.Install(context.Background()))
	require.NoError(t, r.Install(context.Background()))

	assert.Equal(t, 1, r.callCount(t, "pip install"))
	content, err := os.ReadFile(filepath.Join(r.install(t).sourceDir(), "searx", "webapp.py"))
	require.NoError(t, err)
	assert.Equal(t, "x", string(content))
}

func TestInstallRequiresTheLock(t *testing.T) {
	r := testEngine(t, "true", release)
	require.NoError(t, r.Install(context.Background()))

	lines := r.callLines(t)
	require.Len(t, lines, 3, "the version check, the venv and pip")
	venv := lines[1]
	assert.Contains(t, venv, "watchdog.py", "the venv is made under the watchdog too")
	assert.Contains(t, venv, " venv ")
	pip := lines[2]
	inst := r.install(t)
	assert.Contains(t, pip, "pip install")
	assert.Contains(t, pip, "--require-hashes")
	assert.Contains(t, pip, "--cache-dir "+filepath.Join(r.root, "pip-cache"), "pip caches under the engine's root, so a retry reuses its downloads")
	assert.NotContains(t, pip, "--no-cache-dir")
	assert.Contains(t, pip, "-r "+filepath.Join(inst.folder, lockFile))
	lock, err := os.ReadFile(filepath.Join(inst.folder, lockFile))
	require.NoError(t, err)
	assert.Equal(t, requirementsLock, lock)
}

// SearXNG reads its version from searx/version_frozen.py when the source is not a git checkout. Without it, it runs git at
// import, and a machine without git (common on Windows) cannot start the instance.
func TestInstallPinsTheVersionSoStartNeedsNoGit(t *testing.T) {
	r := testEngine(t, "true", release)
	require.NoError(t, r.Install(context.Background()))

	content, err := os.ReadFile(filepath.Join(r.install(t).sourceDir(), "searx", versionFile))
	require.NoError(t, err, "the version is written with the source")
	assert.Contains(t, string(content), `VERSION_STRING = "1.0.0+`+pinnedCommit[:12]+`"`)
	assert.Contains(t, string(content), `GIT_BRANCH = "`+pinnedCommit+`"`)
}

func TestInstallRefusesAnotherArchive(t *testing.T) {
	r := testEngine(t, "true", release)
	r.checksum = strings.Repeat("0", 64)

	require.ErrorContains(t, r.Install(context.Background()), "checksum mismatch")
	assert.Zero(t, r.callCount(t, " venv "))
	assert.Zero(t, r.callCount(t, "pip install"))
	assert.NoFileExists(t, filepath.Join(r.install(t).sourceDir(), "requirements.txt"))
}

func TestInstallKeepsFilesInside(t *testing.T) {
	r := testEngine(t, "true", map[string]string{"top/../../escape": "x", "top/a/../../../escape": "x"})
	// The cleaned names leave the top folder; whatever is left of them stays under the source folder.
	_ = r.Install(context.Background())

	assert.NoFileExists(t, filepath.Join(r.root, "escape"))
	assert.NoFileExists(t, filepath.Join(filepath.Dir(r.root), "escape"))
}

func TestInstallSkipsNamesThatWindowsCannotStore(t *testing.T) {
	r := testEngine(t, "true", map[string]string{
		"searxng-abc/requirements.txt":                    "flask\n",
		"searxng-abc/searx/webapp.py":                     "x",
		"searxng-abc/utils/templates/searxng.conf:socket": "template",
	})
	require.NoError(t, r.Install(context.Background()))

	source := r.install(t).sourceDir()
	assert.FileExists(t, filepath.Join(source, "searx", "webapp.py"))
	assert.NoFileExists(t, filepath.Join(source, "utils", "templates", "searxng.conf:socket"))
}

func TestInstallRedoesAVenvThatIsGone(t *testing.T) {
	cases := map[string]func(t *testing.T, inst install){
		"venv removed": func(t *testing.T, inst install) {
			require.NoError(t, os.RemoveAll(inst.venvDir()))
		},
		"python link broken": func(t *testing.T, inst install) {
			require.NoError(t, os.Remove(inst.venvPython()))
			require.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "gone"), inst.venvPython()))
		},
		"version file removed": func(t *testing.T, inst install) {
			require.NoError(t, os.Remove(filepath.Join(inst.sourceDir(), "searx", versionFile)))
		},
	}
	for name, damage := range cases {
		t.Run(name, func(t *testing.T) {
			r := testEngine(t, "true", release)
			require.NoError(t, r.Install(context.Background()))
			damage(t, r.install(t))

			require.NoError(t, r.Install(context.Background()))

			assert.Equal(t, 2, r.callCount(t, "pip install"), "the venv is installed again")
			_, err := os.Stat(r.install(t).venvPython())
			require.NoError(t, err)
		})
	}
}

func TestInstallKeepsTheWorkingInstallWhenTheReplacementFails(t *testing.T) {
	r := testEngine(t, "true", release)
	ctx := context.Background()
	require.NoError(t, r.Install(ctx))
	working := r.install(t)

	r.setVersion(t, "Python 3.98.0")
	replacement := r.install(t)
	require.NotEqual(t, working.folder, replacement.folder, "another python makes another installation")
	r.setPipFails(t, true)
	require.ErrorContains(t, r.Install(ctx), "install the requirements")

	assert.FileExists(t, filepath.Join(working.folder, markerFile), "the working installation is kept")
	assert.FileExists(t, working.venvPython())
	assert.NoDirExists(t, replacement.folder, "the failed replacement is removed")

	r.setPipFails(t, false)
	require.NoError(t, r.Install(ctx))
	assert.NoDirExists(t, working.folder, "the old installation goes once the new one works")
	assert.FileExists(t, filepath.Join(replacement.folder, markerFile))
}

func TestInstallKeepsWhatIsNotOurs(t *testing.T) {
	r := testEngine(t, "true", release)
	// The user's own folder under the data folder is named like ours, with a file of theirs in it.
	write(t, filepath.Join(r.root, "notes.txt"), "mine")
	write(t, filepath.Join(r.root, "my-folder", "keep.txt"), "mine")
	// An older release of ours, which the install removes.
	old := filepath.Join(r.root, "0123456789ab")
	write(t, filepath.Join(old, markerFile), "Python 3.1")
	write(t, filepath.Join(old, "venv", "bin", "python"), "old")

	require.NoError(t, r.Install(context.Background()))

	assert.FileExists(t, filepath.Join(r.root, "notes.txt"))
	assert.FileExists(t, filepath.Join(r.root, "my-folder", "keep.txt"))
	assert.NoDirExists(t, old)
	assert.FileExists(t, filepath.Join(r.install(t).folder, markerFile))
}

func write(t *testing.T, name string, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(name), 0o700))
	require.NoError(t, os.WriteFile(name, []byte(content), 0o600))
}

func TestInstallSkipsAPythonThatDoesNotRun(t *testing.T) {
	r := testEngine(t, "true", release)
	// The Windows Store alias fails to run; the next candidate is used.
	alias := filepath.Join(r.dir, "python-alias")
	write(t, alias, "#!/bin/sh\necho 'Python was not found' >&2\nexit 9009\n")
	require.NoError(t, os.Chmod(alias, 0o700))
	r.pythons = []string{alias, r.python}

	require.NoError(t, r.Install(context.Background()))

	assert.Equal(t, "Python 3.99.0", r.install(t).version)
}

func TestInstallWithoutPython(t *testing.T) {
	r := testEngine(t, "true", release)
	r.pythons = []string{filepath.Join(t.TempDir(), "missing")}

	require.ErrorContains(t, r.Install(context.Background()), "Python 3.10 or newer with venv is needed")
}

func TestStartServesOnLoopbackAndStops(t *testing.T) {
	r := testEngine(t, serveWebapp(t, false), release)
	require.NoError(t, r.Install(context.Background()))

	instance, err := r.Start(context.Background())
	require.NoError(t, err)
	t.Cleanup(instance.Stop)

	assert.True(t, strings.HasPrefix(instance.URL(), "http://127.0.0.1:"))
	settings, err := os.ReadFile(filepath.Join(r.install(t).folder, "settings.yml"))
	require.NoError(t, err)
	assert.Contains(t, string(settings), `bind_address: "127.0.0.1"`)
	assert.Contains(t, string(settings), "- json")
	assert.Contains(t, string(settings), `instance_name: "`)

	instance.Stop()
	select {
	case <-instance.Done():
	default:
		t.Fatal("Stop returned before the process was gone")
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, instance.URL()+healthPath, nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	if err == nil {
		require.NoError(t, response.Body.Close())
	}
	assert.Error(t, err)
}

func TestStartRefusesWhenNotInstalled(t *testing.T) {
	r := testEngine(t, serveWebapp(t, false), release)

	_, err := r.Start(context.Background())

	require.ErrorContains(t, err, "not installed")
}

func TestStartRefusesAnotherListener(t *testing.T) {
	r := testEngine(t, serveWebapp(t, true), release)
	r.startTimeout = 2 * time.Second
	require.NoError(t, r.Install(context.Background()))

	_, err := r.Start(context.Background())

	// The child answers, but with another instance name: it is not the process launched here.
	require.ErrorContains(t, err, "did not answer")
}

func TestStartReportsAnExit(t *testing.T) {
	r := testEngine(t, "echo boom >&2; exit 3", release)
	require.NoError(t, r.Install(context.Background()))

	_, err := r.Start(context.Background())

	require.ErrorContains(t, err, "it exited")
	assert.Contains(t, err.Error(), "boom")
}

func TestStartKillsWhatTheWebappLeftWhenItExits(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	r := testEngine(t, fmt.Sprintf("sleep 60 & echo $! > %q; exit 3", pidFile), release)
	require.NoError(t, r.Install(context.Background()))

	_, err := r.Start(context.Background())

	require.ErrorContains(t, err, "it exited")
	content, err := os.ReadFile(pidFile)
	require.NoError(t, err)
	pid, err := strconv.Atoi(strings.TrimSpace(string(content)))
	require.NoError(t, err)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	assert.Eventually(t, func() bool { return gone(pid) }, 5*time.Second, 10*time.Millisecond, "the child outlived the webapp")
}

func TestInstallRefusesAPythonOlderThanSearxng(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setVersion(t, "Python 3.9.18")

	require.ErrorContains(t, r.Install(context.Background()), "3.10 or newer")
	assert.Zero(t, r.callCount(t, " venv "))
}

func TestInstallSkipsAnOldPythonForANewerOne(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setVersion(t, "Python 3.9.18")
	newerDir := t.TempDir()
	newer := fakePython(t, newerDir, "true")
	require.NoError(t, os.WriteFile(filepath.Join(newerDir, "version"), []byte("Python 3.12.4\n"), 0o600))
	r.pythons = []string{r.python, newer}

	require.NoError(t, r.Install(context.Background()))

	assert.Equal(t, "Python 3.12.4", r.install(t).version)
}

// secondPython is another usable python next to the rig's own, with the given version.
func secondPython(t *testing.T, version string) string {
	t.Helper()
	dir := t.TempDir()
	python := fakePython(t, dir, "true")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "version"), []byte(version+"\n"), 0o600))
	return python
}

func TestInstallKeepsPython3OverANewerOne(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setVersion(t, "Python 3.12.4")
	r.pythons = []string{r.python, secondPython(t, "Python 3.13.1")}

	require.NoError(t, r.Install(context.Background()))

	assert.Equal(t, "Python 3.12.4", r.install(t).version)
}

func TestInstallFallsBackWhenAPythonCannotInstall(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setVersion(t, "Python 3.13.1")
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, "fail-pip"), []byte("yes"), 0o600))
	r.pythons = []string{r.python, secondPython(t, "Python 3.12.4")}

	require.NoError(t, r.Install(context.Background()))

	// The installation that worked is the one found afterwards, and it is not built again.
	inst := r.install(t)
	assert.Equal(t, "Python 3.12.4", inst.version)
	assert.True(t, inst.ready())
	require.NoError(t, r.Install(context.Background()))
	assert.Equal(t, 1, r.callCount(t, " pip "))
}

func TestRunningInstanceLogsItsTail(t *testing.T) {
	r := testEngine(t, "printf 'one\\ntwo\\n' >&2; "+serveWebapp(t, false), release)
	require.NoError(t, r.Install(context.Background()))
	instance, err := r.Start(context.Background())
	require.NoError(t, err)
	t.Cleanup(instance.Stop)

	logged, ok := instance.(interface{ LogTail() string })
	require.True(t, ok, "the running instance reports its log tail")
	logTailText := logged.LogTail()
	assert.Contains(t, logTailText, "one two")
	assert.NotContains(t, logTailText, "\n")
	assert.LessOrEqual(t, utf8.RuneCountInString(logTailText), 300)
}

// gone reports whether pid has exited. A killed child stays a zombie until its parent reaps it, which is not gone.
func gone(pid int) bool {
	if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		return true
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return err == nil && strings.Contains(string(stat), ") Z")
}
