//go:build unix

package searxng

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHelperWebapp is not a test: it is the webapp the fake python runs, serving the port of the settings file.
func TestHelperWebapp(t *testing.T) {
	settings := os.Getenv("SEARXNG_SETTINGS_PATH")
	if settings == "" {
		return
	}
	content, err := os.ReadFile(settings)
	require.NoError(t, err)
	port := regexp.MustCompile(`port: (\d+)`).FindSubmatch(content)[1]
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "OK") })
	server := &http.Server{Addr: "127.0.0.1:" + string(port), Handler: mux, ReadHeaderTimeout: time.Second}
	require.NoError(t, server.ListenAndServe())
}

// fakePython writes a python that logs its calls, creates venvs by copying itself and runs webapp as told.
func fakePython(t *testing.T, webapp string) (python string, calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	python = filepath.Join(dir, "python3")
	script := fmt.Sprintf(`#!/bin/sh
echo "$*" >> %q
case "$*" in
--version) echo "Python 3.99.0" ;;
"-m venv "*) mkdir -p "$3/bin" && cp %q "$3/bin/python" ;;
"-m pip "*) ;;
"-m searx.webapp") %s ;;
esac
`, calls, python, webapp)
	require.NoError(t, os.WriteFile(python, []byte(script), 0o700))
	return python, calls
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

// testEngine builds an engine over a fake python and a local archive server.
func testEngine(t *testing.T, webapp string, files map[string]string) (*Engine, string) {
	t.Helper()
	python, calls := fakePython(t, webapp)
	content := archive(t, files)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(content) }))
	t.Cleanup(server.Close)
	sum := sha256.Sum256(content)
	engine := New(filepath.Join(t.TempDir(), "searxng"))
	engine.python, engine.url, engine.checksum = python, server.URL, hex.EncodeToString(sum[:])
	engine.startTimeout = 10 * time.Second
	return engine, calls
}

func serveWebapp(t *testing.T) string {
	t.Helper()
	binary, err := os.Executable()
	require.NoError(t, err)
	return fmt.Sprintf("exec %q -test.run='^TestHelperWebapp$'", binary)
}

var release = map[string]string{"searxng-abc/requirements.txt": "flask\n", "searxng-abc/searx/webapp.py": "x"}

func callCount(t *testing.T, calls string, prefix string) int {
	t.Helper()
	content, err := os.ReadFile(calls)
	require.NoError(t, err)
	count := 0
	for line := range strings.Lines(string(content)) {
		if strings.HasPrefix(line, prefix) {
			count++
		}
	}
	return count
}

func TestInstallOnce(t *testing.T) {
	engine, calls := testEngine(t, "true", release)
	require.NoError(t, engine.Install(context.Background()))
	require.NoError(t, engine.Install(context.Background()))

	assert.Equal(t, 1, callCount(t, calls, "-m pip install"))
	content, err := os.ReadFile(filepath.Join(engine.sourceDir(), "searx", "webapp.py"))
	require.NoError(t, err)
	assert.Equal(t, "x", string(content))
}

func TestInstallRefusesAnotherArchive(t *testing.T) {
	engine, calls := testEngine(t, "true", release)
	engine.checksum = strings.Repeat("0", 64)

	require.ErrorContains(t, engine.Install(context.Background()), "checksum mismatch")
	assert.Zero(t, callCount(t, calls, "-m"))
	assert.NoFileExists(t, filepath.Join(engine.sourceDir(), "requirements.txt"))
}

func TestInstallKeepsFilesInside(t *testing.T) {
	engine, _ := testEngine(t, "true", map[string]string{"top/../../escape": "x", "top/a/../../../escape": "x"})
	// The cleaned names leave the top folder; whatever is left of them stays under the source folder.
	_ = engine.Install(context.Background())

	assert.NoFileExists(t, filepath.Join(engine.root, "escape"))
	assert.NoFileExists(t, filepath.Join(filepath.Dir(engine.root), "escape"))
}

func TestInstallWithoutPython(t *testing.T) {
	engine := New(t.TempDir())
	engine.python = filepath.Join(t.TempDir(), "missing")

	require.ErrorContains(t, engine.Install(context.Background()), "python3 is needed")
}

func TestStartServesOnLoopbackAndStops(t *testing.T) {
	engine, _ := testEngine(t, serveWebapp(t), release)
	require.NoError(t, engine.Install(context.Background()))

	instance, err := engine.Start(context.Background())
	require.NoError(t, err)
	t.Cleanup(instance.Stop)

	assert.True(t, strings.HasPrefix(instance.URL(), "http://127.0.0.1:"))
	settings, err := os.ReadFile(filepath.Join(engine.dir(), "settings.yml"))
	require.NoError(t, err)
	assert.Contains(t, string(settings), `bind_address: "127.0.0.1"`)
	assert.Contains(t, string(settings), "- json")

	instance.Stop()
	select {
	case <-instance.Done():
	default:
		t.Fatal("Stop returned before the process was gone")
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, instance.URL()+"/healthz", nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	if err == nil {
		require.NoError(t, response.Body.Close())
	}
	assert.Error(t, err)
}

func TestStartReportsAnExit(t *testing.T) {
	engine, _ := testEngine(t, "echo boom >&2; exit 3", release)
	require.NoError(t, engine.Install(context.Background()))

	_, err := engine.Start(context.Background())

	require.ErrorContains(t, err, "it exited")
	assert.Contains(t, err.Error(), "boom")
}
