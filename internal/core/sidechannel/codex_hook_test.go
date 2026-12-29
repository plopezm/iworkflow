package sidechannel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The codex hooks map the events of codex to the same neutral events claude's hooks do.
func TestCodexTranslateMapsTheHookEventsLikeClaude(t *testing.T) {
	closeDialog := Event{Type: "dialog_end", ID: PermissionDialogID}
	assert.Equal(t, []Event{closeDialog, {Type: "agent_start"}}, TranslateCodex("UserPromptSubmit"))
	assert.Equal(t, []Event{closeDialog, {Type: "agent_settled"}}, TranslateCodex("Stop"))
	assert.Equal(t, []Event{{Type: "dialog_start", ID: PermissionDialogID, Kind: "confirm", Title: CodexPermissionTitle}}, TranslateCodex("PermissionRequest"))
	assert.Equal(t, []Event{closeDialog}, TranslateCodex("PostToolUse"))
	assert.Nil(t, TranslateCodex("SessionStart"), "an event the side channel does not map reports nothing")
}

// Outside iworkflow the hook has no events file in its environment: it does nothing and reports no error.
func TestCodexHookWithoutAnEventsFileDoesNothing(t *testing.T) {
	require.NoError(t, RunCodexHook(strings.NewReader(`{"hook_event_name":"Stop"}`), "Stop", ""))
}

// The hook appends the events it translates, one line each, and closes a permission dialog only while one is open.
func TestCodexHookAppendsTheEventsOfItsDialog(t *testing.T) {
	events := filepath.Join(t.TempDir(), "events.jsonl")
	require.NoError(t, os.WriteFile(events, nil, 0o600))

	require.NoError(t, RunCodexHook(strings.NewReader(""), "UserPromptSubmit", events))
	require.NoError(t, RunCodexHook(strings.NewReader(""), "PermissionRequest", events))
	require.NoError(t, RunCodexHook(strings.NewReader(""), "PostToolUse", events))
	require.NoError(t, RunCodexHook(strings.NewReader(""), "PostToolUse", events), "a second tool use with no dialog open writes nothing")
	require.NoError(t, RunCodexHook(strings.NewReader(""), "Stop", events))

	raw, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Equal(t, strings.Join([]string{
		`{"type":"agent_start"}`,
		`{"type":"dialog_start","id":"claude-permission","kind":"confirm","title":"Codex pide permiso para una acción"}`,
		`{"type":"dialog_end","id":"claude-permission"}`,
		`{"type":"agent_settled"}`,
		"",
	}, "\n"), string(raw))
}

// The events file of a codex launch comes from the environment, and an unknown event name appends nothing.
func TestCodexHookIgnoresAnUnknownEvent(t *testing.T) {
	events := filepath.Join(t.TempDir(), "events.jsonl")
	require.NoError(t, os.WriteFile(events, nil, 0o600))
	require.NoError(t, RunCodexHook(strings.NewReader(""), "SessionStart", events))
	raw, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Empty(t, raw)
}

// The hook command is the same for every task: the events file is never in its arguments.
func TestCodexHookArgsCarryNoTaskData(t *testing.T) {
	assert.Equal(t, []string{Command, CodexTarget, CodexEventFlag, "Stop"}, HookCodexArgs("Stop"))
}
