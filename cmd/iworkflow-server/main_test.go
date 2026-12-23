package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// buildServer builds this package the way `make dist` does, with the given -ldflags, and returns the binary path.
func buildServer(t *testing.T, ldflags string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "iworkflow-server")
	out, err := exec.Command("go", "build", "-p", "2", "-ldflags", ldflags, "-o", bin, ".").CombinedOutput()
	require.NoError(t, err, string(out))
	return bin
}

// runServer runs the built binary and returns its stdout and exit code.
func runServer(t *testing.T, bin string, stdin string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	// The binary reads .env, applies a pending data folder move and opens its log before the options: keep all of
	// that away from the real folders of whoever runs the tests.
	home := t.TempDir()
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "HOME="+home, "USERPROFILE="+home, "IWF_HOME="+filepath.Join(home, "data"),
		"XDG_CONFIG_HOME="+home, "APPDATA="+home)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	if err == nil {
		return string(out), 0
	}
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit)
	return string(out), exit.ExitCode()
}

// The server reports the version stamped at build time, like iworkflow does, and "dev" without the stamp.
func TestServerVersionIsStampedAtBuildTime(t *testing.T) {
	tests := []struct {
		name    string
		ldflags string
		want    string
	}{
		{"unstamped build reports dev", "", "dev"},
		{"stamped build reports the stamped version", "-X main.version=1.2.3", "1.2.3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin := buildServer(t, tt.ldflags)

			got, code := runServer(t, bin, "", "--version")

			assert.Equal(t, 0, code)
			assert.Equal(t, tt.want, strings.TrimSpace(got))
		})
	}
}

// The help names the server, so an operator who runs it sees which binary the usage describes.
func TestServerHelpNamesTheServer(t *testing.T) {
	bin := buildServer(t, "")

	got, code := runServer(t, bin, "", "--help")

	assert.Equal(t, 0, code)
	assert.Contains(t, got, "Uso: iworkflow-server [OPCIONES]")
	assert.NotContains(t, got, "Uso: iworkflow [OPCIONES]")
}

// --no-open stays accepted by the server, which never opens a browser anyway.
func TestServerAcceptsNoOpen(t *testing.T) {
	bin := buildServer(t, "")

	_, code := runServer(t, bin, "", "--no-open", "--help")

	assert.Equal(t, 0, code)
}

// An unknown option is a usage error, as in iworkflow.
func TestServerRejectsAnUnknownOption(t *testing.T) {
	bin := buildServer(t, "")

	_, code := runServer(t, bin, "", "--nope")

	assert.Equal(t, 2, code)
}

// The agents' hook runs the binary that started them, so the server binary must answer the hook command too.
func TestServerRunsTheSideChannelHook(t *testing.T) {
	bin := buildServer(t, "")
	events := filepath.Join(t.TempDir(), "events.jsonl")
	require.NoError(t, os.WriteFile(events, nil, 0o600))

	_, code := runServer(t, bin, `{"hook_event_name":"Stop"}`, "side-channel", "claude", "--events", events)

	assert.Equal(t, 0, code)
	body, err := os.ReadFile(events)
	require.NoError(t, err)
	assert.Equal(t, `{"type":"agent_settled"}`+"\n", string(body))
}
