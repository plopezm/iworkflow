package sidechannel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTranslateMapsEachClaudeHookToTheNeutralEvents(t *testing.T) {
	cases := []struct {
		name    string
		payload string
		want    []Event
	}{
		{
			name:    "a prompt closes an open dialog, then starts the run",
			payload: `{"hook_event_name":"UserPromptSubmit","prompt":"hola"}`,
			want:    []Event{{Type: "dialog_end", ID: PermissionDialogID}, {Type: "agent_start"}},
		},
		{
			name:    "a stop closes an open dialog, then settles the run",
			payload: `{"hook_event_name":"Stop","stop_hook_active":false}`,
			want:    []Event{{Type: "dialog_end", ID: PermissionDialogID}, {Type: "agent_settled"}},
		},
		{
			name:    "a finished tool closes an open dialog",
			payload: `{"hook_event_name":"PostToolUse","tool_name":"Bash"}`,
			want:    []Event{{Type: "dialog_end", ID: PermissionDialogID}},
		},
		{
			name:    "a denied tool closes an open dialog",
			payload: `{"hook_event_name":"PermissionDenied","tool_name":"Bash","reason":"no"}`,
			want:    []Event{{Type: "dialog_end", ID: PermissionDialogID}},
		},
		{
			name:    "a permission prompt opens a confirm dialog titled with its message",
			payload: `{"hook_event_name":"Notification","message":"Claude needs your permission to use Bash","notification_type":"permission_prompt"}`,
			want: []Event{{
				Type:  "dialog_start",
				ID:    PermissionDialogID,
				Kind:  "confirm",
				Title: "Claude needs your permission to use Bash",
			}},
		},
		{
			name:    "an idle notification is a notice, not a dialog",
			payload: `{"hook_event_name":"Notification","message":"waiting","notification_type":"idle_prompt"}`,
			want:    []Event{{Type: "notice", Kind: "info", Title: "waiting"}},
		},
		{
			name:    "a notification without a message reports nothing",
			payload: `{"hook_event_name":"Notification","message":"","notification_type":"idle_prompt"}`,
			want:    nil,
		},
		{
			name:    "a subagent stop does not settle the run",
			payload: `{"hook_event_name":"SubagentStop"}`,
			want:    nil,
		},
		{
			name:    "a session end reports nothing",
			payload: `{"hook_event_name":"SessionEnd","reason":"other"}`,
			want:    nil,
		},
		{
			name:    "an unknown hook reports nothing",
			payload: `{"hook_event_name":"SomethingNew"}`,
			want:    nil,
		},
		{
			name:    "invalid JSON reports nothing",
			payload: `{not json`,
			want:    nil,
		},
		{
			name:    "an empty payload reports nothing",
			payload: ``,
			want:    nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, Translate([]byte(tc.payload)))
		})
	}
}

func TestHookArgsNameTheHiddenCommandAndTheEventsFile(t *testing.T) {
	assert.Equal(t,
		[]string{"side-channel", "claude", "--events", "/side/task/events.jsonl"},
		HookArgs("/side/task/events.jsonl"))
}

func TestRunHookAppendsOneNeutralLinePerEvent(t *testing.T) {
	events := filepath.Join(t.TempDir(), "events.jsonl")
	require.NoError(t, os.WriteFile(events, nil, 0o600))

	require.NoError(t, RunHook(strings.NewReader(`{"hook_event_name":"UserPromptSubmit"}`), events))

	body, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Equal(t, `{"type":"agent_start"}`+"\n", string(body), "no dialog is open, so no dialog_end is written")
}

func TestRunHookWritesADialogEndOnlyWhileADialogIsOpen(t *testing.T) {
	dir := t.TempDir()
	events := filepath.Join(dir, "events.jsonl")
	require.NoError(t, os.WriteFile(events, nil, 0o600))
	marker := filepath.Join(dir, dialogMarkerName)

	require.NoError(t, RunHook(strings.NewReader(
		`{"hook_event_name":"Notification","message":"Allow Bash?","notification_type":"permission_prompt"}`), events))
	assert.FileExists(t, marker, "an open dialog is recorded beside the events")

	require.NoError(t, RunHook(strings.NewReader(`{"hook_event_name":"PostToolUse","tool_name":"Bash"}`), events))
	assert.NoFileExists(t, marker, "the dialog is closed")

	require.NoError(t, RunHook(strings.NewReader(`{"hook_event_name":"PostToolUse","tool_name":"Read"}`), events))

	body, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Equal(t,
		`{"type":"dialog_start","id":"claude-permission","kind":"confirm","title":"Allow Bash?"}`+"\n"+
			`{"type":"dialog_end","id":"claude-permission"}`+"\n",
		string(body), "the second PostToolUse has no open dialog to close, so it writes nothing")
}

func TestRunHookWritesNothingForAnInvalidPayload(t *testing.T) {
	events := filepath.Join(t.TempDir(), "events.jsonl")
	require.NoError(t, os.WriteFile(events, nil, 0o600))

	require.NoError(t, RunHook(strings.NewReader(`{broken`), events))

	body, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Empty(t, body)
}
