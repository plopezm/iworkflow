package irelay

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/sidechannel"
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

	args, err := h.hookArgs(relayproto.TerminalOpen{Name: "claude", Path: "ws/fix", Hook: relayproto.TerminalHookClaude})

	require.NoError(t, err)
	require.Len(t, args, 2)
	require.Equal(t, "--settings", args[0])
	settings := args[1]
	assert.True(t, within(filepath.Join(root, cacheDirName), settings), "the settings live in the node cache: %s", settings)

	events := filepath.Join(root, cacheDirName, agentEventsDirName, EventsFileName("ws/fix"))
	info, err := os.Stat(events)
	require.NoError(t, err, "the events file of the task exists before the agent starts")
	assert.Zero(t, info.Size(), "a launch starts with an empty events file")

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
		"unknown hook":        {Name: "pi", Path: "ws/fix", Hook: "pi"},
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

	args, err := h.hookArgs(relayproto.TerminalOpen{Name: "claude", Path: "ws/fix"})

	require.NoError(t, err)
	assert.Empty(t, args)
}

// The hook names of the node are the ones the master's side channel writes, so the two agree on the events.
func TestClaudeHookEventNamesAreTheOnesTheNodeInstalls(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"UserPromptSubmit", "Stop", "Notification", "PostToolUse", "PermissionDenied"}, ClaudeHookEventNames())
}
