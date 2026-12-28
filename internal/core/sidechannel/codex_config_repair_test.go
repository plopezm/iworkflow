package sidechannel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// groupsWithoutMarkers is the hook groups of a block of exe, as they remain when the marker lines and the notes were lost.
func groupsWithoutMarkers(t *testing.T, exe string) string {
	t.Helper()
	var kept []string
	for _, line := range strings.SplitAfter(codexBlock(exe, ""), "\n") {
		if line == codexBeginMarker+"\n" || line == codexEndMarker+"\n" || strings.HasPrefix(line, "# ") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "")
}

// A config whose markers were lost but whose iworkflow hook groups remain (of an older binary) is repaired: the install
// rewrites the block once and the user's values stay. It is not refused forever.
func TestInstallRepairsItsOwnGroupsWhoseMarkersWereLost(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, codexConfigFile)
	require.NoError(t, os.WriteFile(path, []byte("model = \"gpt\"\n\n"+groupsWithoutMarkers(t, "/old/iwf")), 0o600))

	changed, err := InstallCodexHooks(home, "/new/iwf")
	require.NoError(t, err)
	assert.True(t, changed)

	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	content := string(raw)
	assert.Contains(t, content, `model = "gpt"`)
	assert.Contains(t, content, codexBeginMarker)
	for _, event := range codexHookEvents {
		assert.Equal(t, 1, strings.Count(content, "[[hooks."+event+"]]"), "the old group of %s is replaced, not added to", event)
	}
	assert.NotContains(t, content, "/old/iwf")
	assert.Contains(t, content, "/new/iwf")
}

// Removing a config whose markers were lost removes its iworkflow hook groups too and keeps the user's values.
func TestRemoveCodexHooksRemovesGroupsWhoseMarkersWereLost(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, codexConfigFile)
	require.NoError(t, os.WriteFile(path, []byte("model = \"gpt\"\n\n"+groupsWithoutMarkers(t, "/old/iwf")), 0o600))

	changed, err := RemoveCodexHooks(home)
	require.NoError(t, err)
	assert.True(t, changed)

	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, `model = "gpt"`, strings.TrimSpace(string(raw)))
	assert.NotContains(t, string(raw), "[[hooks.")
}

// The status hooks are opted out with an environment variable: only the value off turns them off, any other keeps them.
func TestCodexStatusHooksOptOutIsReadFromTheEnvironment(t *testing.T) {
	env := func(value string) func(string) string {
		return func(key string) string {
			if key == CodexStatusHooksEnv {
				return value
			}
			return ""
		}
	}
	assert.True(t, CodexStatusHooksEnabled(env("")), "unset keeps them on")
	assert.True(t, CodexStatusHooksEnabled(env("on")))
	assert.False(t, CodexStatusHooksEnabled(env("off")))
	assert.False(t, CodexStatusHooksEnabled(env("OFF")))
}
