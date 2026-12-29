package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/sidechannel"
)

// The hook command the agents run on a node appends the events of the hook to the events file it is given, so a node
// runs the same hook the master's side channel does.
func TestSideChannelHookAppendsTheEventsOfAClaudeHook(t *testing.T) {
	events := filepath.Join(t.TempDir(), "events.jsonl")
	var stderr bytes.Buffer

	code := runSideChannel(strings.NewReader(`{"hook_event_name":"UserPromptSubmit"}`), []string{"claude", "--events", events}, &stderr)

	require.Equal(t, exitOK, code, stderr.String())
	data, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Contains(t, string(data), `{"type":"agent_start"}`)
}

// A hook for another program, or without an events file, is a usage error and writes nothing.
func TestSideChannelRefusesAnUnknownTargetOrNoEventsFile(t *testing.T) {
	var stderr bytes.Buffer
	events := filepath.Join(t.TempDir(), "events.jsonl")

	assert.Equal(t, exitUsage, runSideChannel(strings.NewReader(""), []string{"codex", "--events", events}, &stderr))
	assert.Equal(t, exitUsage, runSideChannel(strings.NewReader(""), []string{"claude"}, &stderr))
	assert.NoFileExists(t, events)
}

// A codex hook reports the event its arguments name to the events file the environment gives the launch.
func TestSideChannelRunsACodexHookFromTheEnvironment(t *testing.T) {
	events := filepath.Join(t.TempDir(), "events.jsonl")
	require.NoError(t, os.WriteFile(events, nil, 0o600))
	t.Setenv(sidechannel.PiEventsEnv, events)
	var stderr bytes.Buffer

	code := runSideChannel(strings.NewReader(""), []string{"codex", "--event", "Stop"}, &stderr)

	require.Equal(t, exitOK, code, stderr.String())
	data, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Equal(t, `{"type":"agent_settled"}`+"\n", string(data))
}

// A codex hook with no events file in its environment is a codex session outside iworkflow: it does nothing and is quiet.
func TestSideChannelCodexHookWithoutEventsDoesNothing(t *testing.T) {
	t.Setenv(sidechannel.PiEventsEnv, "")
	var stderr bytes.Buffer

	assert.Equal(t, exitOK, runSideChannel(strings.NewReader(""), []string{"codex", "--event", "Stop"}, &stderr))
	assert.Empty(t, stderr.String())
}
