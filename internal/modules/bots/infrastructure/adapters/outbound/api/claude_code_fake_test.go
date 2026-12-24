package api_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
)

// fakeClaude is tests/fixtures/fake_claude_print.py copied into the test's own temporary folder as `claude`. The real
// CLI is never run: a test that calls it would spend the user's subscription.
type fakeClaude struct {
	dir  string
	path string
}

// fakeConfig is what the fake answers; see the fixture's header.
type fakeConfig struct {
	Replies []string `json:"replies,omitempty"`
	Exit    int      `json:"exit,omitempty"`
	Stderr  string   `json:"stderr,omitempty"`
	Sleep   float64  `json:"sleep,omitempty"`
	Events  string   `json:"events,omitempty"`
}

// recordedCall is one call the fake received.
type recordedCall struct {
	Argv  []string          `json:"argv"`
	Stdin string            `json:"stdin"`
	Env   map[string]string `json:"env"`
	Cwd   string            `json:"cwd"`
}

// newFakeClaude copies the fixture and writes its configuration. It skips where python3 or a POSIX shell is missing.
func newFakeClaude(t *testing.T, cfg fakeConfig) *fakeClaude {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake CLI is a POSIX script")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 runs the fake CLI")
	}
	script, err := os.ReadFile(filepath.Join(repoRoot(t), "tests", "fixtures", "fake_claude_print.py"))
	require.NoError(t, err)
	dir := t.TempDir()
	path := filepath.Join(dir, "claude")
	require.NoError(t, os.WriteFile(path, script, 0o755))
	fake := &fakeClaude{dir: dir, path: path}
	fake.configure(t, cfg)
	return fake
}

func (f *fakeClaude) configure(t *testing.T, cfg fakeConfig) {
	t.Helper()
	data, err := json.Marshal(cfg)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(f.dir, "config.json"), data, 0o600))
}

// calls returns what the fake received, in order.
func (f *fakeClaude) calls(t *testing.T) []recordedCall {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, "calls.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(t, err)
	var out []recordedCall
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var call recordedCall
		require.NoError(t, json.Unmarshal([]byte(line), &call))
		out = append(out, call)
	}
	return out
}

// repoRoot walks up from this test file to the folder that holds go.mod.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, parent, dir, "go.mod not found above the test")
		dir = parent
	}
}

// envelope is the single result object `claude -p --output-format json` prints.
func envelope(t *testing.T, result string, isError bool) string {
	t.Helper()
	subtype := "success"
	if isError {
		subtype = "error_during_execution"
	}
	data, err := json.Marshal(map[string]any{
		"type": "result", "subtype": subtype, "is_error": isError, "result": result,
		"usage": map[string]int{"input_tokens": 12, "output_tokens": 7},
	})
	require.NoError(t, err)
	return string(data)
}

// claudeCodeModel builds the chat model of a claude-code provider with the given configuration.
func claudeCodeModel(t *testing.T, cfg api.ClaudeCodeConfig, modelName string) outbound.ChatModel {
	t.Helper()
	provider := newProvider(t, models.KindClaudeCode, "", "", "")
	chat := api.NewChatModels(fakeProviders{provider.ID(): provider}, nil, api.WithClaudeCode(cfg))
	model, err := chat.For(context.Background(), models.ModelRef{ProviderID: provider.ID(), Model: modelName})
	require.NoError(t, err)
	return model
}
