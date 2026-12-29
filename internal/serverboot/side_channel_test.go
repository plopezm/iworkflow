package serverboot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/sidechannel"
)

func TestSideChannelHookAppendsTheTranslatedLineAndExitsZero(t *testing.T) {
	events := filepath.Join(t.TempDir(), "events.jsonl")
	require.NoError(t, os.WriteFile(events, nil, 0o600))

	code := runSideChannel([]string{"claude", "--events", events}, strings.NewReader(`{"hook_event_name":"Stop"}`))

	assert.Equal(t, 0, code)
	body, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Equal(t, `{"type":"agent_settled"}`+"\n", string(body))
}

func TestSideChannelHookWithBadArgumentsWritesNothingAndExitsZero(t *testing.T) {
	dir := t.TempDir()
	events := filepath.Join(dir, "events.jsonl")

	for _, args := range [][]string{
		nil,
		{"pi", "--events", events},
		{"claude", "--events"},
		{"claude", "--file", events},
	} {
		code := runSideChannel(args, strings.NewReader(`{"hook_event_name":"Stop"}`))
		assert.Equal(t, 0, code, "a hook must never break Claude: args %v", args)
	}
	assert.NoFileExists(t, events)
}

// The codex hook of the server binary appends the event its arguments name, to the events file of the environment.
func TestSideChannelCodexHookReadsTheEventsFromTheEnvironment(t *testing.T) {
	events := filepath.Join(t.TempDir(), "events.jsonl")
	require.NoError(t, os.WriteFile(events, nil, 0o600))
	t.Setenv(sidechannel.PiEventsEnv, events)

	code := runSideChannel([]string{"codex", "--event", "UserPromptSubmit"}, strings.NewReader(""))

	assert.Equal(t, 0, code)
	body, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Equal(t, `{"type":"agent_start"}`+"\n", string(body))
}
