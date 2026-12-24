package di_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
	"iworkflow/internal/modules/bots/infrastructure/di"
)

// fakeCLI copies tests/fixtures/fake_claude_print.py into the test's folder as `claude` and writes its answers. The real
// CLI is never run.
func fakeCLI(t *testing.T, replies ...string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake CLI is a POSIX script")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 runs the fake CLI")
	}
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, parent, dir)
		dir = parent
	}
	script, err := os.ReadFile(filepath.Join(dir, "tests", "fixtures", "fake_claude_print.py"))
	require.NoError(t, err)
	folder := t.TempDir()
	path := filepath.Join(folder, "claude")
	require.NoError(t, os.WriteFile(path, script, 0o755))
	config, err := json.Marshal(map[string]any{"replies": replies})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "config.json"), config, 0o600))
	return path
}

// cliResult is the envelope `claude -p --output-format json` prints for an answer.
func cliResult(t *testing.T, result string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": result,
		"usage": map[string]int{"input_tokens": 3, "output_tokens": 2}})
	require.NoError(t, err)
	return string(data)
}

// TestBotWithAClaudeCodeProviderRunsEndToEnd: a bot whose chat provider is claude-code runs RunBot through the real
// module wiring, makes one tool round trip (session_search), and gets the final answer. The CLI is the fake.
func TestBotWithAClaudeCodeProviderRunsEndToEnd(t *testing.T) {
	ctx := context.Background()
	binary := fakeCLI(t,
		cliResult(t, `{"tool_calls":[{"name":"session_search","arguments":{"query":"hola"}}]}`),
		cliResult(t, "Hecho"),
	)
	module, err := di.NewModule(dbtest.New(t), t.TempDir(), nil, di.WithClaudeCode(api.ClaudeCodeConfig{Binary: binary}))
	require.NoError(t, err)
	provider, err := module.CreateProvider.Execute(ctx, application.ProviderInput{Name: "Claude Code", Kind: models.KindClaudeCode})
	require.NoError(t, err)
	bot, err := module.CreateBot.Execute(ctx, models.BotSpec{
		Name: "Ana", SystemPrompt: "Eres Ana.", Chat: models.ModelRef{ProviderID: provider.ID(), Model: "sonnet"},
		Effort: models.EffortLow, Workdir: t.TempDir(), Toolsets: []models.Toolset{models.ToolSessionSearch},
	})
	require.NoError(t, err)

	result, err := module.RunBot.Execute(ctx, application.RunInput{BotID: bot.ID(), Text: "busca hola", Kind: models.SessionChat})

	require.NoError(t, err)
	assert.Equal(t, "Hecho", result.Text)
	assert.Equal(t, 2, result.Iterations, "one tool call, then the answer")
	type recorded struct {
		Argv  []string `json:"argv"`
		Stdin string   `json:"stdin"`
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(binary), "calls.jsonl"))
	require.NoError(t, err)
	var calls []recorded
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var call recorded
		require.NoError(t, json.Unmarshal([]byte(line), &call))
		calls = append(calls, call)
	}
	require.Len(t, calls, 2)
	assert.Contains(t, calls[0].Argv, "--model=sonnet")
	assert.Contains(t, calls[1].Stdin, `"tool":"session_search"`, "the tool result goes back to the model as a tool_result turn")
	assert.Contains(t, calls[1].Stdin, `"role":"tool_result"`)
}
