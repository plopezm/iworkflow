package irelay

import (
	"bytes"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/sidechannel"
	"iworkflow/internal/irelay/pty"
)

// captureSession is a program that starts and ends at once. It keeps the options the node started it with, so a test can
// read the arguments and the environment the hook gave the program.
type captureSession struct {
	fakeSession
	opts *pty.StartOptions
}

func (s *captureSession) Start(opts pty.StartOptions) error {
	*s.opts = opts
	return nil
}

// startCapture runs one launch of open on h and returns the options the program was started with and the status answered.
func startCapture(t *testing.T, h *TerminalHandler, open relayproto.TerminalOpen) (pty.StartOptions, int) {
	t.Helper()
	var opts pty.StartOptions
	h.newSession = func() pty.Session { return &captureSession{opts: &opts} }
	code := launchOf(t, h, open)
	return opts, code
}

// piNodeFor is nodeHandlerFor with the task folder ws/fix created, since a launch starts in an existing folder.
func piNodeFor(t *testing.T) (*TerminalHandler, string) {
	t.Helper()
	h, root := nodeHandlerFor(t)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ws", "fix"), 0o750))
	return h, root
}

// piLaunch is a pi launch of the task ws/fix on a node, the launch the pi hook tests repeat.
func piLaunch() relayproto.TerminalOpen {
	return relayproto.TerminalOpen{Name: "pi", Path: "ws/fix", Hook: relayproto.TerminalHookPi, Rows: 24, Cols: 80}
}

// The pi hook loads the extension the node embeds, from a file the node writes under its cache for the launch, and the
// events file of the task is the one the extension appends to. The master never sends either path.
func TestPiHookInstallsTheEmbeddedExtensionAndTheEventsEnvironment(t *testing.T) {
	t.Parallel()
	h, root := nodeHandlerFor(t)

	launch, err := h.hookArgs(piLaunch())

	require.NoError(t, err)
	require.Len(t, launch.args, 2)
	require.Equal(t, "-e", launch.args[0], "pi loads the extension with -e")
	extension := launch.args[1]
	assert.True(t, within(filepath.Join(root, cacheDirName), extension), "the extension lives in the node cache: %s", extension)
	assert.Equal(t, filepath.Dir(extension), taskHookDir(root, "ws/fix"), "the extension is in the hook folder of the task")

	body, err := os.ReadFile(extension)
	require.NoError(t, err)
	assert.Equal(t, sidechannel.PiExtension(), body, "the node writes the extension it embeds, byte for byte")

	events := filepath.Join(root, cacheDirName, agentEventsDirName, EventsFileName("ws/fix"))
	assert.Equal(t, []string{
		sidechannel.PiEventsEnv + "=" + events,
		sidechannel.InteractiveHostEnv + "=1",
	}, launch.env, "the node sets the events file and the gentle-shell host flag")
	assert.Equal(t, []string{extension}, launch.files, "the launch removes the extension it wrote when it ends")
}

// The program of a pi launch starts with the extension and the node's environment, and the events variable names the
// node's events file, never a path the master sent.
func TestPiHookLaunchStartsTheProgramWithTheHookEnvironment(t *testing.T) {
	t.Parallel()
	h, root := piNodeFor(t)

	opts, code := startCapture(t, h, piLaunch())

	require.Equal(t, http.StatusOK, code)
	require.GreaterOrEqual(t, len(opts.Args), 2)
	assert.Equal(t, "-e", opts.Args[0], "the extension is loaded before the program's own arguments")
	events := filepath.Join(root, cacheDirName, agentEventsDirName, EventsFileName("ws/fix"))
	assert.Contains(t, opts.Env, sidechannel.PiEventsEnv+"="+events)
	assert.Contains(t, opts.Env, sidechannel.InteractiveHostEnv+"=1")
	assert.Contains(t, opts.Env, "PATH="+os.Getenv("PATH"), "the program keeps the environment of the node")
}

// The master cannot choose the environment of the program: the open request has no field for it, and a crafted one that
// names the variable is not read.
func TestPiHookWireCannotSetTheHookEnvironment(t *testing.T) {
	t.Parallel()
	h, root := piNodeFor(t)
	payload := []byte(`{"path":"ws/fix","name":"pi","hook":"pi","rows":24,"cols":80,` +
		`"env":["IWF_SIDE_CHANNEL=/tmp/crafted.jsonl","GENTLE_SHELL_INTERACTIVE_HOST=0"]}`)
	var buf bytes.Buffer
	require.NoError(t, relayproto.WriteFrame(&buf, relayproto.FrameOpen, payload))
	var opts pty.StartOptions
	h.newSession = func() pty.Session { return &captureSession{opts: &opts} }
	req := httptest.NewRequest(http.MethodPost, relayproto.TerminalPath, &buf)
	rec := httptest.NewRecorder()

	h.serve(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	events := filepath.Join(root, cacheDirName, agentEventsDirName, EventsFileName("ws/fix"))
	assert.Contains(t, opts.Env, sidechannel.PiEventsEnv+"="+events)
	assert.NotContains(t, opts.Env, sidechannel.PiEventsEnv+"=/tmp/crafted.jsonl")
	assert.NotContains(t, opts.Env, sidechannel.InteractiveHostEnv+"=0")
}

// presentSession records the options of the launch and whether the extension file it names exists when the program starts.
type presentSession struct {
	fakeSession
	opts    *pty.StartOptions
	present *bool
}

func (s *presentSession) Start(opts pty.StartOptions) error {
	*s.opts = opts
	if len(opts.Args) > 1 {
		*s.present = fileExists(opts.Args[1])
	}
	return nil
}

// fileExists reports whether path is an existing file.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// The extension a pi launch wrote exists while the program runs and is removed when the launch ends. A file of another launch of
// the task is left as it was: the test seeds one, so the removal is checked against a folder that is not empty.
func TestPiHookExtensionIsRemovedWhenTheLaunchEnds(t *testing.T) {
	t.Parallel()
	h, root := piNodeFor(t)
	dir := taskHookDir(root, "ws/fix")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	sibling := filepath.Join(dir, piExtensionPrefix+"0000000000000002"+piExtensionSuffix)
	require.NoError(t, os.WriteFile(sibling, []byte("another launch"), 0o600))
	var opts pty.StartOptions
	var present bool
	h.newSession = func() pty.Session { return &presentSession{opts: &opts, present: &present} }

	code := launchOf(t, h, piLaunch())

	require.Equal(t, http.StatusOK, code)
	require.Len(t, opts.Args, 2, "the launch names the extension it wrote")
	assert.True(t, present, "the extension exists while the program runs")
	assert.NoFileExists(t, opts.Args[1], "the launch removes the extension it wrote")
	assert.FileExists(t, sibling, "the launch leaves the file of another launch alone")
}

// A pi launch needs the program it belongs to, the same as a claude launch.
func TestPiHookNeedsAProgram(t *testing.T) {
	t.Parallel()
	h, _ := nodeHandlerFor(t)

	_, err := h.hookArgs(relayproto.TerminalOpen{Path: "ws/fix", Hook: relayproto.TerminalHookPi})

	var refused *apiError
	require.True(t, errors.As(err, &refused), "the refusal is an API error")
	assert.Equal(t, 400, refused.status)
}

// The sweep knows the names of the pi extension files, so a stray one left by a node that stopped is removed with the
// settings.
func TestSweepNamesCoverThePiExtensionFiles(t *testing.T) {
	t.Parallel()
	assert.True(t, isHookFileName(piExtensionPrefix+"0000000000000001"+piExtensionSuffix))
	assert.True(t, isHookFileName(claudeSettingsPrefix+"0000000000000001"+claudeSettingsSuffix))
	assert.False(t, isHookFileName("pi-side-channel-notes.txt"))
}

// The hook kinds are the ones the node translates: pi is one of them, and every name has its own installer.
func TestHookKindsAreTheOnesTheNodeInstalls(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{relayproto.TerminalHookClaude, relayproto.TerminalHookPi, relayproto.TerminalHookCodex} {
		_, ok := hookInstaller(kind)
		assert.True(t, ok, kind)
	}
	_, ok := hookInstaller("cursor")
	assert.False(t, ok)
}

// taskHookDir is the folder under the node cache where the hook files of the task are written.
func taskHookDir(root string, rel string) string {
	return filepath.Join(root, cacheDirName, agentHooksDirName, hex.EncodeToString([]byte(rel)))
}
