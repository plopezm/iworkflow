package serverboot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The headless server never opens a browser, whatever the command line says.
func TestHeadlessProgramNeverOpensTheBrowser(t *testing.T) {
	for _, args := range [][]string{nil, {"--no-open"}, {"--addr", "127.0.0.1:9000"}} {
		command, err := parseCommand(Program{Name: "iworkflow-server"}, args)

		require.NoError(t, err)
		assert.False(t, command.Options.OpenBrowser, "args %v", args)
	}
}

// The desktop program keeps opening the browser unless --no-open is given.
func TestDesktopProgramOpensTheBrowserUnlessNoOpen(t *testing.T) {
	desktop := Program{Name: "iworkflow", OpensBrowser: true}

	command, err := parseCommand(desktop, nil)
	require.NoError(t, err)
	assert.True(t, command.Options.OpenBrowser)

	command, err = parseCommand(desktop, []string{"--no-open"})
	require.NoError(t, err)
	assert.False(t, command.Options.OpenBrowser)
}

// The hook command of the agents is answered before any start-up, by the server binary too.
func TestMainRunsTheSideChannelHookOfTheServer(t *testing.T) {
	events := filepath.Join(t.TempDir(), "events.jsonl")
	require.NoError(t, os.WriteFile(events, nil, 0o600))

	code := Main(Program{Name: "iworkflow-server"}, []string{"side-channel", "claude", "--events", events}, strings.NewReader(`{"hook_event_name":"Stop"}`))

	assert.Equal(t, 0, code)
	body, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Equal(t, `{"type":"agent_settled"}`+"\n", string(body))
}
