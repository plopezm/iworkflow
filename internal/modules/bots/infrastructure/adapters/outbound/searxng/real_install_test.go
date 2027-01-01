//go:build unix

package searxng

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRealInstallWithoutSystemPython is the real run: it downloads the pinned SearXNG and the pinned portable Python, installs
// the requirements from the hashed lock, starts the instance and asks it for a search. It needs the network, so it runs only
// with IWF_REAL_SEARXNG=1, and only on linux/amd64, the platform whose archives it is pinned to. The data folder is a fresh
// temporary folder and PATH holds no python, so the install can only use the portable one. Run it with:
//
//	IWF_REAL_SEARXNG=1 go test -p 2 -count=1 -timeout 40m -run '^TestRealInstallWithoutSystemPython$' -v ./internal/modules/bots/infrastructure/adapters/outbound/searxng/
func TestRealInstallWithoutSystemPython(t *testing.T) {
	if os.Getenv("IWF_REAL_SEARXNG") != "1" {
		t.Skip("set IWF_REAL_SEARXNG=1 to download SearXNG and its Python (network, minutes)")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the real run is pinned for linux/amd64")
	}
	t.Setenv("PATH", t.TempDir())
	home := t.TempDir()
	engine := New(filepath.Join(home, "searxng"))
	ctx, cancel := context.WithTimeout(context.Background(), installTimeout+downloadTimeout)
	defer cancel()

	require.NoError(t, engine.Install(ctx))
	instance, err := engine.Start(ctx)
	require.NoError(t, err)
	t.Cleanup(instance.Stop)

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, instance.URL()+"/search?q=golang&format=json", nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	t.Cleanup(func() { _ = response.Body.Close() })
	require.Equal(t, http.StatusOK, response.StatusCode)
	assert.Contains(t, response.Header.Get("Content-Type"), "application/json")
	var answer struct {
		Query   string            `json:"query"`
		Results []json.RawMessage `json:"results"`
	}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&answer))
	assert.Equal(t, "golang", answer.Query)
	assert.NotNil(t, answer.Results, "the answer is SearXNG's JSON, whatever the upstream engines returned")
	t.Logf("GET /search?q=golang&format=json: %d %s, query %q, %d results", response.StatusCode, response.Header.Get("Content-Type"), answer.Query, len(answer.Results))

	instance.Stop()
	installed := folderBytes(t, filepath.Join(home, "searxng"))
	portable := folderBytes(t, filepath.Join(home, "searxng", "*", "python"))
	t.Logf("measured: installation %d bytes, portable Python folder %d bytes, started at %s", installed, portable, time.Now().Format(time.RFC3339))
}

// folderBytes sums the regular files under pattern, a glob whose matches are walked (the measure of the disk they take).
func folderBytes(t *testing.T, pattern string) int64 {
	t.Helper()
	roots, err := filepath.Glob(pattern)
	require.NoError(t, err)
	var total int64
	for _, root := range roots {
		require.NoError(t, filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.Type().IsRegular() {
				info, err := entry.Info()
				if err != nil {
					return err
				}
				total += info.Size()
			}
			return nil
		}))
	}
	return total
}

// TestRealPinnedPythonArchivesUnpack downloads each pinned portable Python through the install's own download (its SHA-256 is
// checked), unpacks it and nothing else, and checks that the interpreter is there. It needs the network (about 140 MB in all),
// so it runs only with IWF_REAL_SEARXNG=1. The folders are temporary and removed with the test.
func TestRealPinnedPythonArchivesUnpack(t *testing.T) {
	if os.Getenv("IWF_REAL_SEARXNG") != "1" {
		t.Skip("set IWF_REAL_SEARXNG=1 to download the pinned Python archives (network)")
	}
	for _, platform := range []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64", "windows/amd64"} {
		goos, goarch, _ := strings.Cut(platform, "/")
		t.Run(platform, func(t *testing.T) {
			release := portablePython(goos, goarch)
			require.NotNil(t, release)
			engine := New(t.TempDir())
			dest := filepath.Join(t.TempDir(), "python")

			err := engine.fetchVerified(context.Background(), "Python", release.url, release.checksum, release.maxArchive, t.TempDir(), func(archive io.Reader) error {
				return unpackPython(archive, dest, release.maxUnpacked)
			})

			require.NoError(t, err)
			interpreter := filepath.Join(dest, "bin", "python3")
			if goos == "windows" {
				interpreter = filepath.Join(dest, "python.exe")
			}
			assert.FileExists(t, interpreter)
		})
	}
}
