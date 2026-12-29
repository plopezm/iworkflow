package codex

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/env"
)

// The fork runs through the login shell of the user, which may export a CODEX_HOME of its own. The MCP servers are read from the
// codex home that codex reads in that shell, not from the HOME the fork was given.
func TestForkArgsReadsTheCodexHomeTheLoginShellExports(t *testing.T) {
	profileHome := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(profileHome, "config.toml"), []byte("[mcp_servers.\"srv.profile\"]\ncommand = \"x\"\n"), 0o600))
	userHome := t.TempDir()
	a := newBtwRuntimeAdapter("codex", "")
	a.mcp.loginHome = func([]env.Var) (string, error) { return profileHome, nil }

	args, err := a.forkArgs(t.TempDir(), []env.Var{{Key: "HOME", Value: userHome}})

	require.NoError(t, err)
	assert.Equal(t, []string{"-c", `mcp_servers={"srv.profile"={enabled=false}}`}, args[:2], "the server of the profile's codex home is disabled")
}

// A login shell that cannot say which codex home codex reads refuses the question: the fork is not started with unknown servers.
func TestForkRefusesWhenTheLoginShellCannotSayWhichCodexHomeItReads(t *testing.T) {
	a := newBtwRuntimeAdapter("codex", "")
	a.mcp.loginHome = func([]env.Var) (string, error) { return "", errors.New("login shell failed") }

	_, err := a.forkArgs(t.TempDir(), []env.Var{{Key: "HOME", Value: t.TempDir()}})

	require.Error(t, err)
}
