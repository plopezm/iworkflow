package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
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

// Only a ChatGPT sign-in is a subscription session. An API key login is readable and not connected, as the bot provider reads it.
func TestCodexProbeCountsOnlyAChatGPTSignIn(t *testing.T) {
	cases := map[string]struct {
		status   string
		loggedIn bool
	}{
		"chatgpt sign-in":    {status: "Logged in using ChatGPT", loggedIn: true},
		"api key login":      {status: "Logged in using an API key - sk-***", loggedIn: false},
		"api key configured": {status: "API key configured - sk-***", loggedIn: false},
		"not logged in":      {status: "Not logged in", loggedIn: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			port := newSessionPort(t, map[models.AgentRuntime]string{
				models.RuntimeCodex: fakeCLI(t, "echo '"+tc.status+"' >&2"),
			})
			loggedIn, err := port.Probe(context.Background(), models.RuntimeCodex)
			require.NoError(t, err)
			assert.Equal(t, tc.loggedIn, loggedIn)
		})
	}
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

// Claude's status answer that is JSON but has no loggedIn (or a null one) says nothing about the session: it is unreadable,
// not a signed-out answer.
func TestClaudeStatusWithoutLoggedInIsUnreadable(t *testing.T) {
	for name, body := range map[string]string{
		"no loggedIn field": `echo '{"email": "x"}'`,
		"null loggedIn":     `echo '{"loggedIn": null}'`,
		"empty object":      `echo '{}'`,
	} {
		t.Run(name, func(t *testing.T) {
			port := newSessionPort(t, map[models.AgentRuntime]string{models.RuntimeClaude: fakeCLI(t, body)})
			_, err := port.Probe(context.Background(), models.RuntimeClaude)
			require.ErrorIs(t, err, agenterrors.ErrSessionUnreadable)
		})
	}
}

// The status and the sign-in of a CLI run with the CLI's own variables only: API keys and tokens of the environment are
// dropped, and the config folders that hold the subscription login are kept.
func TestSignInAndStatusDropKeysAndKeepConfigDirs(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "OPENAI_API_KEY", "CODEX_API_KEY"} {
		t.Setenv(name, "secret-value")
	}
	claudeDir := filepath.Join(dir, "claude-config")
	codexDir := filepath.Join(dir, "codex-home")
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	t.Setenv("CODEX_HOME", codexDir)
	claudeStatus := filepath.Join(dir, "claude-status.env")
	claudeLogin := filepath.Join(dir, "claude-login.env")
	codexStatus := filepath.Join(dir, "codex-status.env")
	codexLogin := filepath.Join(dir, "codex-login.env")
	port := newSessionPort(t, map[models.AgentRuntime]string{
		models.RuntimeClaude: fakeCLI(t, `if [ "$2" = status ]; then env > "`+claudeStatus+`"; echo '{"loggedIn": true}'; else env > "`+claudeLogin+`"; fi`),
		models.RuntimeCodex:  fakeCLI(t, `if [ "$2" = status ]; then env > "`+codexStatus+`"; echo 'Logged in using ChatGPT' >&2; else env > "`+codexLogin+`"; fi`),
	})

	_, err := port.Probe(context.Background(), models.RuntimeClaude)
	require.NoError(t, err)
	_, err = port.Probe(context.Background(), models.RuntimeCodex)
	require.NoError(t, err)
	require.NoError(t, port.Start(context.Background(), models.RuntimeClaude))
	require.NoError(t, port.Start(context.Background(), models.RuntimeCodex))

	for _, path := range []string{claudeStatus, claudeLogin, codexStatus, codexLogin} {
		require.Eventually(t, func() bool {
			raw, readErr := os.ReadFile(path)
			return readErr == nil && strings.HasSuffix(string(raw), "\n") && strings.Contains(string(raw), "PATH=")
		}, 5*time.Second, 10*time.Millisecond, path)
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		env := string(raw)
		assert.NotContains(t, env, "secret-value", path)
		assert.NotContains(t, env, "ANTHROPIC_API_KEY=", path)
		assert.NotContains(t, env, "OPENAI_API_KEY=", path)
		assert.Contains(t, env, "CLAUDE_CONFIG_DIR="+claudeDir, path)
		assert.Contains(t, env, "CODEX_HOME="+codexDir, path)
	}
}
