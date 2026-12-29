package terminal

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/sidechannel"
	"iworkflow/internal/modules/tasks/domain/models"
)

// installCodexFor runs the codex profile install of a launch with the codex home of home.
func installCodexFor(t *testing.T, home string) channelLaunch {
	t.Helper()
	t.Setenv("CODEX_HOME", home)
	launch, err := codexProfile("codex", "/usr/bin/iwf").install("/wt", "/events")
	require.NoError(t, err)
	return launch
}

// configOf returns the codex config of home, and whether it exists.
func configOf(t *testing.T, home string) (string, bool) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if os.IsNotExist(err) {
		return "", false
	}
	require.NoError(t, err)
	return string(raw), true
}

// The status hooks opted out with IWF_CODEX_STATUS_HOOKS=off are never written: the launch has no side channel.
func TestCodexStatusHooksOptedOutAreNotWritten(t *testing.T) {
	home := t.TempDir()
	t.Setenv(sidechannel.CodexStatusHooksEnv, "off")

	launch := installCodexFor(t, home)

	assert.Empty(t, launch.env)
	_, exists := configOf(t, home)
	assert.False(t, exists, "no config is written when the hooks are opted out")
}

// Opting out after a block was installed removes the block at the next launch, so it stays off.
func TestCodexStatusHooksOptedOutRemoveTheBlockAtTheNextLaunch(t *testing.T) {
	home := t.TempDir()
	t.Setenv(sidechannel.CodexStatusHooksEnv, "")
	installCodexFor(t, home)
	content, exists := configOf(t, home)
	require.True(t, exists)
	require.Contains(t, content, "[[hooks.")

	t.Setenv(sidechannel.CodexStatusHooksEnv, "off")
	installCodexFor(t, home)

	content, _ = configOf(t, home)
	assert.NotContains(t, content, "[[hooks.")
}

// A codex launch whose node predates the hook kind runs without the hook and logs a warning, so the lost side channel is visible.
func TestCodexHookRefusedByAnOlderNodeLogsAWarning(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	term, nodes := newFakeTerminal(), &fakeNodeAgents{refuseHooks: true}
	runtime := NewCodexTerminalRuntime(term, testCodex, "/opt/iwf/iworkflow").WithNodeTerminal(nodes)
	DispatchExits(term, runtime)
	id := newTask(t)
	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))
	require.NoError(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix"}))

	assert.Contains(t, logs.String(), "level=WARN")
	assert.Contains(t, logs.String(), "codex")
}

// The retry without the hook is codex's only: a claude launch that an older node refuses for its hook is not retried.
func TestClaudeHookRefusedByAnOlderNodeIsNotRetried(t *testing.T) {
	term, nodes := newFakeTerminal(), &fakeNodeAgents{refuseHooks: true}
	runtime := NewClaudeTerminalRuntime(term, testClaude, "/opt/iwf/iworkflow").WithNodeTerminal(nodes)
	DispatchExits(term, runtime)
	id := newTask(t)
	require.NoError(t, runtime.Start(nodeCtx(), id, "/wt", false, models.LaunchOptions{}, &recordingSink{}))

	require.Error(t, runtime.Send(nodeCtx(), id, models.PromptCommand{Message: "fix"}))

	// The node records only the launches it accepts: a retry without the hook would be one of them.
	assert.Empty(t, nodes.calls(), "the launch is not sent again without its hook")
}
