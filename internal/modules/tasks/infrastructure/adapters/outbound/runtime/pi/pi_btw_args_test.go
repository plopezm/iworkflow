package pi

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// One fork is one pi process: it forks the session file into a temporary session folder, with no extension but the
// one of the session's provider, and only the read-only tools.
func TestBtwArgsForkTheSessionFileInAFreshFolderWithoutExtensions(t *testing.T) {
	require.Equal(t, []string{
		"-ne", "-ns",
		"--fork", "/work/s.jsonl",
		"--session-dir", "/tmp/iwf-btw-pi-1",
		"--tools", "read,grep,find,ls",
		"--mode", "json", "-p",
	}, btwArgs("/work/s.jsonl", "/tmp/iwf-btw-pi-1", nil))
}

func TestBtwArgsLoadOnlyTheGivenExtensions(t *testing.T) {
	args := btwArgs("/work/s.jsonl", "/tmp/x", []string{"/agent/npm/node_modules/pi-claude-bridge"})

	assert.Equal(t, []string{"-ne", "-ns", "-e", "/agent/npm/node_modules/pi-claude-bridge"}, args[:4])
	assert.NotContains(t, args, "--no-session", "a fork cannot be combined with --no-session")
}

func TestBtwArgsNeverGrantWriteTools(t *testing.T) {
	args := btwArgs("/work/s.jsonl", "/tmp/x", nil)

	tools := args[indexOf(t, args, "--tools")+1]
	assert.Equal(t, "read,grep,find,ls", tools)
	for _, forbidden := range []string{"bash", "edit", "write"} {
		assert.NotContains(t, tools, forbidden)
	}
}

// The provider of the session decides the extension: a provider that comes from a package loads its extension, a
// built-in one loads none, and the configuration overrides the discovery.
func TestBtwExtensionsLoadTheExtensionOfAPackagedProvider(t *testing.T) {
	config := BtwConfig{AgentDir: "/home/u/.pi/agent"}

	assert.Equal(t, []string{"/home/u/.pi/agent/npm/node_modules/pi-claude-bridge"}, btwExtensions(config, "claude-bridge"))
	assert.Empty(t, btwExtensions(config, "anthropic"), "a built-in provider needs no extension")
	assert.Empty(t, btwExtensions(config, ""), "a session with no model change has no provider to load")
}

func TestBtwExtensionsConfigurationOverridesTheDiscovery(t *testing.T) {
	config := BtwConfig{AgentDir: "/home/u/.pi/agent", Extensions: []string{"/opt/bridge"}}

	assert.Equal(t, []string{"/opt/bridge"}, btwExtensions(config, "claude-bridge"))
	assert.Equal(t, []string{"/opt/bridge"}, btwExtensions(config, "anthropic"))
}

// The provider of a session is the one of its last model change: the model the session keeps.
func TestSessionProviderIsTheProviderOfTheLastModelChange(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	require.NoError(t, os.WriteFile(file, []byte(
		`{"type":"session","version":3,"id":"a","cwd":"/w"}`+"\n"+
			`{"type":"model_change","id":"1","provider":"anthropic","modelId":"x"}`+"\n"+
			`{"type":"message","id":"2","message":{"role":"user","content":"hola"}}`+"\n"+
			`{"type":"model_change","id":"3","provider":"claude-bridge","modelId":"claude-haiku-5-5"}`+"\n"), 0o600))

	provider, err := sessionProvider(file)

	require.NoError(t, err)
	assert.Equal(t, "claude-bridge", provider)
}

func TestSessionProviderIsEmptyWithoutAModelChange(t *testing.T) {
	file := filepath.Join(t.TempDir(), "s.jsonl")
	require.NoError(t, os.WriteFile(file, []byte(`{"type":"session","version":3,"id":"a","cwd":"/w"}`+"\n"), 0o600))

	provider, err := sessionProvider(file)

	require.NoError(t, err)
	assert.Empty(t, provider)
}

func indexOf(t *testing.T, args []string, flag string) int {
	t.Helper()
	for i, arg := range args {
		if arg == flag {
			return i
		}
	}
	require.Failf(t, "missing flag", "%s is not in %v", flag, args)
	return -1
}
