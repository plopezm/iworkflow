package irelay

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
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

// nodeHandlerFor returns a terminal handler over one root of the node, and the root itself (symlinks resolved).
func nodeHandlerFor(t *testing.T) (*TerminalHandler, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	roots, err := NewRoots([]string{root})
	require.NoError(t, err)
	return NewTerminalHandler(roots, slog.New(slog.NewTextHandler(io.Discard, nil))), root
}

// A Claude launch on the node gets its hooks from a settings file the node writes itself: the hook runs the node's own
// binary and appends to the node's events file of the task, and the master never names either path.
func TestAgentHookInstallsTheClaudeHooksOfTheTaskUnderTheNodeCache(t *testing.T) {
	t.Parallel()
	h, root := nodeHandlerFor(t)

	launch, err := h.hookArgs(relayproto.TerminalOpen{Name: "claude", Path: "ws/fix", Hook: relayproto.TerminalHookClaude})

	require.NoError(t, err)
	require.Len(t, launch.args, 2)
	require.Equal(t, "--settings", launch.args[0])
	require.Len(t, launch.files, 1)
	settings := launch.files[0]
	require.Equal(t, settings, launch.args[1], "the launch loads the settings file it returns")
	assert.True(t, within(filepath.Join(root, cacheDirName), settings), "the settings live in the node cache: %s", settings)

	events := filepath.Join(root, cacheDirName, agentEventsDirName, EventsFileName("ws/fix"))
	_, err = os.Stat(events)
	assert.ErrorIs(t, err, fs.ErrNotExist, "the events file is created once the program has started, not while the settings are written")

	exe, err := os.Executable()
	require.NoError(t, err)
	body, err := os.ReadFile(settings)
	require.NoError(t, err)
	var parsed struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Type    string   `json:"type"`
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	require.NoError(t, json.Unmarshal(body, &parsed))
	require.Len(t, parsed.Hooks, len(ClaudeHookEventNames()))
	for _, name := range ClaudeHookEventNames() {
		groups := parsed.Hooks[name]
		require.Len(t, groups, 1, name)
		require.Len(t, groups[0].Hooks, 1, name)
		assert.Equal(t, "command", groups[0].Hooks[0].Type, name)
		assert.Equal(t, exe, groups[0].Hooks[0].Command, "the hook runs the node's own binary: %s", name)
		assert.Equal(t, sidechannel.HookArgs(events), groups[0].Hooks[0].Args, "the hook appends to the node's events file: %s", name)
	}
}

// Only a hook the node knows is installed: a name it does not translate, or a launch with no program, is refused.
func TestAgentHookRefusesAHookTheNodeDoesNotTranslate(t *testing.T) {
	t.Parallel()
	h, _ := nodeHandlerFor(t)
	cases := map[string]relayproto.TerminalOpen{
		"unknown hook":        {Name: "cursor", Path: "ws/fix", Hook: "cursor"},
		"hook without a name": {Path: "ws/fix", Hook: relayproto.TerminalHookClaude},
	}
	for name, open := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := h.hookArgs(open)
			require.Error(t, err)
			var refused *apiError
			require.True(t, errors.As(err, &refused), "the refusal is an API error")
			assert.Equal(t, 400, refused.status)
			assert.Equal(t, relayproto.CodeInvalidRequest, refused.code)
		})
	}
}

// Without a hook the launch gets no arguments: the node adds nothing to what the master names.
func TestAgentLaunchWithoutAHookAddsNoArguments(t *testing.T) {
	t.Parallel()
	h, _ := nodeHandlerFor(t)

	launch, err := h.hookArgs(relayproto.TerminalOpen{Name: "claude", Path: "ws/fix"})

	require.NoError(t, err)
	assert.Empty(t, launch.args)
}

// The hook names of the node are the ones the master's side channel writes, so the two agree on the events.
func TestClaudeHookEventNamesAreTheOnesTheNodeInstalls(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"UserPromptSubmit", "Stop", "Notification", "PostToolUse", "PermissionDenied"}, ClaudeHookEventNames())
}

// launchOf runs one launch of the task on h the way the master opens a terminal, and returns the status it answers.
func launchOf(t *testing.T, h *TerminalHandler, open relayproto.TerminalOpen) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, relayproto.TerminalPath, bytes.NewReader(openFrame(t, open)))
	rec := httptest.NewRecorder()
	h.serve(rec, req)
	return rec.Code
}

// hookLaunch is a Claude launch of the task ws/fix on a node, the launch the hook tests repeat.
func hookLaunch() relayproto.TerminalOpen {
	return relayproto.TerminalOpen{Name: "sh", Path: "ws/fix", Hook: relayproto.TerminalHookClaude, Rows: 24, Cols: 80}
}

// A second launch of a task, as a resume or a new session does, must not cut the events the hooks wrote before it: the
// producer that follows the file still reads them, and then the lines written after the launch, once each.
func TestSecondLaunchKeepsTheEventsTheHooksWroteBeforeIt(t *testing.T) {
	h, root := nodeHandlerFor(t)
	h.newSession = func() pty.Session { return &fakeSession{} }
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ws", "fix"), 0o750))
	eventsDir := filepath.Join(root, cacheDirName, agentEventsDirName)
	events := filepath.Join(eventsDir, EventsFileName("ws/fix"))
	hub := NewEventHub(silentLogger())
	subscription, cancel := hub.Subscribe()
	defer cancel()
	follower := NewAgentEventProducer(eventsDir, hub, silentLogger())

	require.Equal(t, http.StatusOK, launchOf(t, h, hookLaunch()))
	appendTo(t, events, `{"type":"agent_start"}`+"\n")
	require.Equal(t, http.StatusOK, launchOf(t, h, hookLaunch()))

	require.NoError(t, follower.Scan())
	assert.JSONEq(t, `{"type":"agent_start"}`, string(nextHubEvent(t, subscription).Payload), "the event written before the second launch is still read")

	appendTo(t, events, `{"type":"agent_settled"}`+"\n")
	require.NoError(t, follower.Scan())
	assert.JSONEq(t, `{"type":"agent_settled"}`, string(nextHubEvent(t, subscription).Payload))
	noHubEvent(t, subscription)
}

// A launch whose program does not start leaves neither its settings file nor an events file behind.
func TestFailedLaunchLeavesNoSettingsOrEventsFile(t *testing.T) {
	h, root := nodeHandlerFor(t)
	h.newSession = func() pty.Session { return &fakeSession{startErr: errors.New("no pty")} }
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ws", "fix"), 0o750))

	require.Equal(t, http.StatusInternalServerError, launchOf(t, h, hookLaunch()))

	assert.Empty(t, settingsFilesOfTask(t, root), "the settings of a launch that never started are removed")
	_, err := os.Stat(filepath.Join(root, cacheDirName, agentEventsDirName, EventsFileName("ws/fix")))
	assert.ErrorIs(t, err, fs.ErrNotExist, "the events file of a launch that never started is not created")
}

// A failed relaunch never truncates the events file of the task: what the hooks wrote stays in it.
func TestFailedRelaunchKeepsTheEventsOfTheTask(t *testing.T) {
	h, root := nodeHandlerFor(t)
	h.newSession = func() pty.Session { return &fakeSession{} }
	require.NoError(t, os.MkdirAll(filepath.Join(root, "ws", "fix"), 0o750))
	events := filepath.Join(root, cacheDirName, agentEventsDirName, EventsFileName("ws/fix"))
	require.Equal(t, http.StatusOK, launchOf(t, h, hookLaunch()))
	appendTo(t, events, `{"type":"agent_start"}`+"\n")

	h.newSession = func() pty.Session { return &fakeSession{startErr: errors.New("no pty")} }
	require.Equal(t, http.StatusInternalServerError, launchOf(t, h, hookLaunch()))

	content, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Equal(t, `{"type":"agent_start"}`+"\n", string(content))
}

// A codex launch on the node adds no argument: the node writes the codex hook block into the codex home of the node, and the
// launch gets the events file of its task in the environment, under the node cache.
func TestAgentHookInstallsTheCodexHookOfTheTaskOnTheNode(t *testing.T) {
	h, root := nodeHandlerFor(t)
	t.Setenv("CODEX_HOME", t.TempDir())

	launch, err := h.hookArgs(relayproto.TerminalOpen{Name: "codex", Path: "ws/fix", Hook: relayproto.TerminalHookCodex})

	require.NoError(t, err)
	assert.Empty(t, launch.args)
	assert.Empty(t, launch.files, "the hooks live in the codex config, not in a file of the launch")
	events := filepath.Join(root, cacheDirName, agentEventsDirName, EventsFileName("ws/fix"))
	assert.Equal(t, []string{sidechannel.PiEventsEnv + "=" + events}, launch.env)
	exe, err := os.Executable()
	require.NoError(t, err)
	config, err := os.ReadFile(filepath.Join(os.Getenv("CODEX_HOME"), "config.toml"))
	require.NoError(t, err)
	assert.Contains(t, string(config), "side-channel codex --event Stop")
	assert.Contains(t, string(config), exe)
}

// A codex hook the node cannot write leaves the launch without events, and the launch goes on.
func TestAgentHookFailureLeavesTheCodexLaunchWithoutEvents(t *testing.T) {
	h, _ := nodeHandlerFor(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	require.NoError(t, os.WriteFile(filepath.Join(home, "config.toml"), []byte("hooks.Stop = []\n"), 0o600))

	launch, err := h.hookArgs(relayproto.TerminalOpen{Name: "codex", Path: "ws/fix", Hook: relayproto.TerminalHookCodex})

	require.NoError(t, err, "the launch is not refused for its hooks")
	assert.Empty(t, launch.env)
	assert.Empty(t, launch.args)
}

// A node that opted out of the codex status hooks (IWF_CODEX_STATUS_HOOKS=off) launches codex without events, and the block a
// former launch wrote into the codex config is removed, so codex runs none of its hooks.
func TestAgentHookOptOutRemovesTheCodexBlockAndLaunchesWithoutEvents(t *testing.T) {
	h, _ := nodeHandlerFor(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	open := relayproto.TerminalOpen{Name: "codex", Path: "ws/fix", Hook: relayproto.TerminalHookCodex}
	_, err := h.hookArgs(open)
	require.NoError(t, err)
	before, err := os.ReadFile(filepath.Join(home, "config.toml"))
	require.NoError(t, err)
	require.Contains(t, string(before), "side-channel codex", "the first launch wrote the block")
	t.Setenv(sidechannel.CodexStatusHooksEnv, "off")

	launch, err := h.hookArgs(open)

	require.NoError(t, err)
	assert.Empty(t, launch.env, "an opted-out launch has no status events")
	// The file held only the block, so removing the block removes the file: codex finds no hook of iworkflow in its home.
	_, statErr := os.Stat(filepath.Join(home, "config.toml"))
	assert.True(t, os.IsNotExist(statErr), "the block of a former launch is removed")
}
