package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
