package irelay

import (
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/irelay/pty"
)

// heldSession is a program that runs until the test ends it: Start reports that it began, and Wait returns once release is
// closed. It stands in for a Claude session that is still running while another launch of the same task starts.
type heldSession struct {
	*fakeSession
	began   chan<- struct{}
	release <-chan struct{}
}

func (s *heldSession) Start(opts pty.StartOptions) error {
	if err := s.fakeSession.Start(opts); err != nil {
		return err
	}
	select {
	case s.began <- struct{}{}:
	default:
	}
	return nil
}

func (s *heldSession) Wait() (int, error) {
	<-s.release
	return 0, nil
}

// runningLaunch is one launch of the task that holds its program until end is called.
type runningLaunch struct {
	code    chan int
	release chan struct{}
	once    sync.Once
}

// startHeldLaunch runs one launch of the task on h in the background, and returns once its program has started. The launch
// is ended when the test ends, so a failing assertion never leaves it running.
func startHeldLaunch(t *testing.T, h *TerminalHandler) *runningLaunch {
	t.Helper()
	began := make(chan struct{}, 1)
	run := &runningLaunch{code: make(chan int, 1), release: make(chan struct{})}
	h.newSession = func() pty.Session {
		return &heldSession{fakeSession: &fakeSession{}, began: began, release: run.release}
	}
	t.Cleanup(run.end)
	go func() { run.code <- launchOf(t, h, hookLaunch()) }()
	select {
	case <-began:
	case <-time.After(5 * time.Second):
		require.FailNow(t, "the held program did not start")
	}
	return run
}

// end lets the held program finish. It is safe to call more than once.
func (r *runningLaunch) end() {
	r.once.Do(func() { close(r.release) })
}

// wait returns the status the launch answered once it has finished.
func (r *runningLaunch) wait(t *testing.T) int {
	t.Helper()
	select {
	case code := <-r.code:
		return code
	case <-time.After(5 * time.Second):
		require.FailNow(t, "the launch did not finish")
		return 0
	}
}

// taskSettingsDir is the folder under root where the settings of the task ws/fix are written.
func taskSettingsDir(root string) string {
	return filepath.Join(root, cacheDirName, agentHooksDirName, hex.EncodeToString([]byte("ws/fix")))
}

// settingsFilesOfTask lists the settings files the task ws/fix has on the node, in name order.
func settingsFilesOfTask(t *testing.T, root string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(taskSettingsDir(root), "*.json"))
	require.NoError(t, err)
	return files
}

// A failed relaunch of a task does not remove the settings a still-running launch of the same task uses: the running
// session keeps its settings file, unchanged, and the relaunch that failed leaves nothing of its own behind.
func TestFailedRelaunchLeavesTheSettingsOfTheRunningLaunchIntact(t *testing.T) {
	h, root := nodeHandlerFor(t)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ws", "fix"), 0o750))
	first := startHeldLaunch(t, h)
	before := settingsFilesOfTask(t, root)
	require.Len(t, before, 1, "the running launch has its settings file")
	content, err := os.ReadFile(before[0])
	require.NoError(t, err)

	h.newSession = func() pty.Session { return &fakeSession{startErr: errors.New("no pty")} }
	require.Equal(t, http.StatusInternalServerError, launchOf(t, h, hookLaunch()))

	assert.Equal(t, before, settingsFilesOfTask(t, root), "the failed relaunch removes none of the running launch's settings")
	after, err := os.ReadFile(before[0])
	require.NoError(t, err, "the running launch's settings are still readable")
	assert.Equal(t, content, after)
	first.end()
	assert.Equal(t, http.StatusOK, first.wait(t))
}

// A successful relaunch gets settings of its own. While the first session runs, its settings file stays readable and
// unchanged; once each session has ended, its own settings file is removed and the other one is kept as long as it runs.
func TestSuccessfulRelaunchGetsItsOwnSettingsAndTheFirstStaysReadable(t *testing.T) {
	h, root := nodeHandlerFor(t)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ws", "fix"), 0o750))
	first := startHeldLaunch(t, h)
	firstFiles := settingsFilesOfTask(t, root)
	require.Len(t, firstFiles, 1)
	firstContent, err := os.ReadFile(firstFiles[0])
	require.NoError(t, err)

	second := startHeldLaunch(t, h)
	both := settingsFilesOfTask(t, root)
	require.Len(t, both, 2, "the relaunch writes settings of its own, next to the running launch's")
	require.Contains(t, both, firstFiles[0])
	after, err := os.ReadFile(firstFiles[0])
	require.NoError(t, err, "the first session's settings stay readable while it runs")
	assert.Equal(t, firstContent, after)

	second.end()
	assert.Equal(t, http.StatusOK, second.wait(t))
	assert.Equal(t, firstFiles, settingsFilesOfTask(t, root), "the ended relaunch removes its own settings, and only them")
	first.end()
	assert.Equal(t, http.StatusOK, first.wait(t))
	assert.Empty(t, settingsFilesOfTask(t, root), "the settings of every ended launch are removed")
}

// The sweep removes the settings a node left behind when it stopped during a launch, once they are older than the retention.
// It keeps a young stray, and it keeps a running launch's settings whatever their age.
func TestSweepRemovesOldStraySettingsAndKeepsARunningLaunchsSettings(t *testing.T) {
	h, root := nodeHandlerFor(t)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ws", "fix"), 0o750))
	running := startHeldLaunch(t, h)
	runningFiles := settingsFilesOfTask(t, root)
	require.Len(t, runningFiles, 1)
	old := time.Now().Add(-(hookSettingsRetention + time.Hour))
	require.NoError(t, os.Chtimes(runningFiles[0], old, old), "the running launch's settings are old, and still in use")

	dir := taskSettingsDir(root)
	oldStray := filepath.Join(dir, claudeSettingsPrefix+"0000000000000001"+claudeSettingsSuffix)
	youngStray := filepath.Join(dir, claudeSettingsPrefix+"0000000000000002"+claudeSettingsSuffix)
	require.NoError(t, os.WriteFile(oldStray, []byte("{}"), 0o600))
	require.NoError(t, os.WriteFile(youngStray, []byte("{}"), 0o600))
	require.NoError(t, os.Chtimes(oldStray, old, old))

	h.newSession = func() pty.Session { return &fakeSession{startErr: errors.New("no pty")} }
	h.hooks.resetSweepThrottle()
	require.Equal(t, http.StatusInternalServerError, launchOf(t, h, hookLaunch()))

	_, err := os.Stat(oldStray)
	assert.ErrorIs(t, err, os.ErrNotExist, "a stray older than the retention is swept")
	_, err = os.Stat(youngStray)
	assert.NoError(t, err, "a stray younger than the retention is kept")
	_, err = os.Stat(runningFiles[0])
	assert.NoError(t, err, "the running launch's settings are kept, whatever their age")
	running.end()
	assert.Equal(t, http.StatusOK, running.wait(t))
}

// The sweep reads every task folder of the node under the lock every launch takes, so it runs at most once per interval: a
// launch right after another does not pay for a second scan, and a stray left in between waits for the next one.
func TestSweepRunsAtMostOncePerInterval(t *testing.T) {
	h, root := nodeHandlerFor(t)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ws", "fix"), 0o750))
	h.newSession = func() pty.Session { return &fakeSession{startErr: errors.New("no pty")} }
	require.Equal(t, http.StatusInternalServerError, launchOf(t, h, hookLaunch()), "the first launch sweeps")

	old := time.Now().Add(-(hookSettingsRetention + time.Hour))
	oldStray := filepath.Join(taskSettingsDir(root), claudeSettingsPrefix+"0000000000000009"+claudeSettingsSuffix)
	require.NoError(t, os.WriteFile(oldStray, []byte("{}"), 0o600))
	require.NoError(t, os.Chtimes(oldStray, old, old))

	require.Equal(t, http.StatusInternalServerError, launchOf(t, h, hookLaunch()))
	_, err := os.Stat(oldStray)
	assert.NoError(t, err, "a launch right after a sweep does not scan again")

	h.hooks.resetSweepThrottle()
	require.Equal(t, http.StatusInternalServerError, launchOf(t, h, hookLaunch()))
	_, err = os.Stat(oldStray)
	assert.ErrorIs(t, err, os.ErrNotExist, "the next interval sweeps the stray")
}
