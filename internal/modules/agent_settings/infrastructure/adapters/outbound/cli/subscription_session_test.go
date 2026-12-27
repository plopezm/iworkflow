package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/clilogin"
	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
)

// fakeCLI writes an executable stand-in for a sign-in CLI whose body is the shell script.
func fakeCLI(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cli")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755)) //nolint:gosec // a test stand-in must be executable
	return path
}

func newSessionPort(t *testing.T, bins map[models.AgentRuntime]string) *SubscriptionSessionAdapter {
	t.Helper()
	runner := clilogin.NewRunner()
	t.Cleanup(runner.Close)
	return NewSubscriptionSessionAdapter(runner, bins)
}

// Claude's status is JSON on stdout: loggedIn decides. An exit status alone is not trusted.
func TestClaudeProbeReadsLoggedInFromItsJSONStatus(t *testing.T) {
	signedIn := newSessionPort(t, map[models.AgentRuntime]string{
		models.RuntimeClaude: fakeCLI(t, `echo '{"loggedIn": true, "email": "x"}'`),
	})
	signedOut := newSessionPort(t, map[models.AgentRuntime]string{
		models.RuntimeClaude: fakeCLI(t, `echo '{"loggedIn": false}'; exit 1`),
	})

	loggedIn, err := signedIn.Probe(context.Background(), models.RuntimeClaude)
	require.NoError(t, err)
	assert.True(t, loggedIn)

	loggedIn, err = signedOut.Probe(context.Background(), models.RuntimeClaude)
	require.NoError(t, err)
	assert.False(t, loggedIn)
}

// Codex answers its status on stderr and exits 1 when signed out.
func TestCodexProbeReadsItsStatusFromStderr(t *testing.T) {
	signedIn := newSessionPort(t, map[models.AgentRuntime]string{
		models.RuntimeCodex: fakeCLI(t, `echo 'Logged in using ChatGPT' >&2`),
	})
	signedOut := newSessionPort(t, map[models.AgentRuntime]string{
		models.RuntimeCodex: fakeCLI(t, `echo 'Not logged in' >&2; exit 1`),
	})

	loggedIn, err := signedIn.Probe(context.Background(), models.RuntimeCodex)
	require.NoError(t, err)
	assert.True(t, loggedIn)

	loggedIn, err = signedOut.Probe(context.Background(), models.RuntimeCodex)
	require.NoError(t, err)
	assert.False(t, loggedIn)
}

// A CLI that is not on this machine is reported as not installed, and an unreadable status as unreadable.
func TestProbeReportsAMissingCLIAndAnUnreadableStatus(t *testing.T) {
	port := newSessionPort(t, map[models.AgentRuntime]string{
		models.RuntimeClaude: filepath.Join(t.TempDir(), "absent"),
		models.RuntimeCodex:  fakeCLI(t, `echo 'garbage'`),
	})

	_, err := port.Probe(context.Background(), models.RuntimeClaude)
	require.ErrorIs(t, err, agenterrors.ErrCLINotInstalled)

	_, err = port.Probe(context.Background(), models.RuntimeCodex)
	require.ErrorIs(t, err, agenterrors.ErrSessionUnreadable)
}

// A sign-in runs through the shared runner: one per CLI, visible as progress, and cancel ends it.
func TestSignInRunsOnePerCLIAndCancelEndsIt(t *testing.T) {
	port := newSessionPort(t, map[models.AgentRuntime]string{
		models.RuntimeCodex: fakeCLI(t, `echo 'https://auth.example/oauth'; sleep 30`),
	})
	ctx := context.Background()

	require.NoError(t, port.Start(ctx, models.RuntimeCodex))
	require.Eventually(t, func() bool {
		progress := port.Progress(models.RuntimeCodex)
		return progress.Active && progress.URL == "https://auth.example/oauth"
	}, 5*time.Second, 20*time.Millisecond)

	require.ErrorIs(t, port.Start(ctx, models.RuntimeCodex), agenterrors.ErrLoginInProgress)
	require.NoError(t, port.Cancel(models.RuntimeCodex))
	assert.False(t, port.Progress(models.RuntimeCodex).Active)
	require.ErrorIs(t, port.Cancel(models.RuntimeCodex), agenterrors.ErrLoginNotPending)
}
