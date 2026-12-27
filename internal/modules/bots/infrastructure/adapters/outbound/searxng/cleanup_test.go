//go:build unix

package searxng

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInstallSucceedsWhenAnOlderInstallCannotBeRemoved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	r := testEngine(t, "true", release)
	old := filepath.Join(r.root, "0123456789ab")
	write(t, filepath.Join(old, markerFile), "Python 3.1")
	write(t, filepath.Join(old, "venv", "bin", "python"), "old")
	// The folder that holds the old python cannot be emptied, so the removal of the old installation fails.
	bin := filepath.Join(old, "venv", "bin")
	require.NoError(t, os.Chmod(bin, 0o500))
	t.Cleanup(func() { _ = os.Chmod(bin, 0o700) })

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	require.NoError(t, r.Install(context.Background()), "the new installation is ready; the cleanup failure does not fail it")

	assert.FileExists(t, filepath.Join(r.install(t).folder, markerFile))
	assert.DirExists(t, old)
	assert.Contains(t, logs.String(), "older installation")
}

// age makes folder look untouched since long before any build still running could have started.
func age(t *testing.T, folder string) {
	t.Helper()
	old := time.Now().Add(-2 * installTimeout)
	require.NoError(t, os.Chtimes(folder, old, old))
}

// Another app sharing the root may be building right now: a fresh unmarked folder is left alone.
func TestInstallKeepsABuildThatMayStillBeRunning(t *testing.T) {
	r := testEngine(t, "true", release)
	building := filepath.Join(r.root, "aaaaaaaaaaaa-bbbbbbbbbbbb")
	write(t, filepath.Join(building, watchdogFile), "x")

	require.NoError(t, r.Install(context.Background()))

	assert.DirExists(t, building)
}

func TestInstallRemovesInterruptedBuildsWithOurNames(t *testing.T) {
	r := testEngine(t, "true", release)
	// A build killed before its marker: a folder under our name that holds our files, for an older python or lock.
	interrupted := filepath.Join(r.root, "aaaaaaaaaaaa-bbbbbbbbbbbb")
	write(t, filepath.Join(interrupted, watchdogFile), "x")
	write(t, filepath.Join(interrupted, "src", "searx", "webapp.py"), "x")
	lockOnly := filepath.Join(r.root, "cccccccccccc-dddddddddddd")
	write(t, filepath.Join(lockOnly, lockFile), "x")
	age(t, interrupted)
	age(t, lockOnly)

	require.NoError(t, r.Install(context.Background()))

	assert.NoDirExists(t, interrupted)
	assert.NoDirExists(t, lockOnly)
	assert.FileExists(t, filepath.Join(r.install(t).folder, markerFile))
}

// A build killed before its marker that is still too recent to tell from a running one is kept, and the kept folder is
// logged, so the leftover is observable; once it is old enough, a later start removes it.
func TestInstallLogsAnUnfinishedBuildItSkipsAsTooRecent(t *testing.T) {
	r := testEngine(t, "true", release)
	building := filepath.Join(r.root, "aaaaaaaaaaaa-bbbbbbbbbbbb")
	write(t, filepath.Join(building, watchdogFile), "x")
	// Another folder that is not ours is never logged, however recent it is.
	write(t, filepath.Join(r.root, "my-folder", watchdogFile), "theirs")

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	require.NoError(t, r.Install(context.Background()))

	assert.DirExists(t, building)
	assert.Contains(t, logs.String(), building, "the skipped folder is logged")
	assert.NotContains(t, logs.String(), "my-folder", "a folder that is not ours is not logged")

	age(t, building)
	require.NoError(t, r.Install(context.Background()))

	assert.NoDirExists(t, building, "a later start removes it once it is old enough")
	assert.FileExists(t, filepath.Join(r.root, "my-folder", watchdogFile))
}

func TestInstallKeepsWhatIsNotAnInterruptedBuild(t *testing.T) {
	r := testEngine(t, "true", release)
	// Not our name, with our file in it.
	write(t, filepath.Join(r.root, "my-folder", watchdogFile), "theirs")
	// Our shape of name, but nothing of ours in it.
	write(t, filepath.Join(r.root, "eeeeeeeeeeee-ffffffffffff", "notes.txt"), "theirs")
	// Our shape of name with our file, but not the lowercase hex of ours.
	write(t, filepath.Join(r.root, "AAAAAAAAAAAA-bbbbbbbbbbbb", watchdogFile), "theirs")
	// Our name and our file, but a file rather than a folder.
	write(t, filepath.Join(r.root, "111111111111-222222222222"), "theirs")

	require.NoError(t, r.Install(context.Background()))

	assert.FileExists(t, filepath.Join(r.root, "my-folder", watchdogFile))
	assert.FileExists(t, filepath.Join(r.root, "eeeeeeeeeeee-ffffffffffff", "notes.txt"))
	assert.FileExists(t, filepath.Join(r.root, "AAAAAAAAAAAA-bbbbbbbbbbbb", watchdogFile))
	assert.FileExists(t, filepath.Join(r.root, "111111111111-222222222222"))
}

func TestInstallDoesNotFollowALinkOutOfTheRoot(t *testing.T) {
	r := testEngine(t, "true", release)
	outside := t.TempDir()
	write(t, filepath.Join(outside, watchdogFile), "theirs")
	link := filepath.Join(r.root, "333333333333-444444444444")
	require.NoError(t, os.MkdirAll(r.root, 0o700))
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	require.NoError(t, r.Install(context.Background()))

	assert.FileExists(t, filepath.Join(outside, watchdogFile), "the link's target is never removed")
}
