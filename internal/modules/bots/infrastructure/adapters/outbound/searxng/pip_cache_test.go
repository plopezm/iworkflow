//go:build unix

package searxng

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pipCacheOf is the pip cache of the engine: a folder of the root, beside the installations.
func pipCacheOf(r rig) string { return filepath.Join(r.root, "pip-cache") }

// A failed pip keeps its cache for the retry, and the cleanup of the other installations does not take it for one of its own.
func TestPipCacheSurvivesAFailedInstallAndTheNextCleanup(t *testing.T) {
	r := testEngine(t, "true", release)
	r.setPipFails(t, true)
	cache := pipCacheOf(r)
	wheel := filepath.Join(cache, "wheels", "flask.whl")
	write(t, wheel, "partial download")

	require.ErrorContains(t, r.Install(context.Background()), "install the requirements")
	assert.FileExists(t, wheel, "the failed attempt keeps its cache for the retry")

	r.cleanup(install{folder: filepath.Join(r.root, "aaaaaaaaaaaa-bbbbbbbbbbbb")})
	assert.FileExists(t, wheel, "the cleanup does not remove the cache")
}

// The retry passes the same cache to pip, and a successful install removes it.
func TestPipCacheIsReusedByTheRetryAndRemovedOnSuccess(t *testing.T) {
	r := testEngine(t, "true", release)
	cache := pipCacheOf(r)
	write(t, filepath.Join(cache, "wheels", "flask.whl"), "partial download")
	r.setPipFails(t, true)
	require.Error(t, r.Install(context.Background()))

	r.setPipFails(t, false)
	require.NoError(t, r.Install(context.Background()))

	assert.Equal(t, 2, r.callCount(t, "pip install"))
	assert.Equal(t, 2, r.callCount(t, "--cache-dir "+cache), "both attempts use the same cache")
	assert.NoDirExists(t, cache, "a successful install removes the cache")
	assert.FileExists(t, r.install(t).marker())
}

// A cache that cannot be removed after a successful install is logged, and the install still succeeds.
func TestPipCacheRemovalFailureOnlyLogs(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	r := testEngine(t, "true", release)
	locked := filepath.Join(pipCacheOf(r), "locked")
	write(t, filepath.Join(locked, "flask.whl"), "x")
	require.NoError(t, os.Chmod(locked, 0o500))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	require.NoError(t, r.Install(context.Background()))

	assert.FileExists(t, r.install(t).marker())
	assert.Contains(t, logs.String(), "pip cache")
}

// An inherited PIP_CACHE_DIR never reaches pip, and the flag is the only cache setting it gets.
func TestPipCacheIsNotRedirectedByAnInheritedPipEnv(t *testing.T) {
	t.Setenv("PIP_CACHE_DIR", filepath.Join(t.TempDir(), "elsewhere"))

	for _, entry := range childEnv() {
		assert.False(t, strings.HasPrefix(entry, "PIP_CACHE_DIR="), "pip gets no inherited cache setting")
	}
}
