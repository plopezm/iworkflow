package api_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
)

// fakeCodexBinary is the stand-in codex CLI of the tests (tests/fixtures/fake_codex.sh). CODEX_HOME is a temporary folder
// that holds a login, so the fake never reaches the user's.
func fakeCodexBinary(t *testing.T) (binary string, home string) {
	t.Helper()
	fixture, err := filepath.Abs("../../../../../../../tests/fixtures/fake_codex.sh")
	require.NoError(t, err)
	home = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(home, "session"), []byte("in\n"), 0o600))
	t.Setenv("CODEX_HOME", home)
	return fixture, home
}

// codexModel builds the chat model of a codex provider with the given configuration.
func codexModel(t *testing.T, cfg api.CodexConfig) outbound.ChatModel {
	t.Helper()
	provider := newProvider(t, models.KindCodex, "", "", "")
	chat := api.NewChatModels(fakeProviders{provider.ID(): provider}, nil, api.WithCodex(cfg))
	model, err := chat.For(context.Background(), models.ModelRef{ProviderID: provider.ID(), Model: "gpt-5"})
	require.NoError(t, err)
	return model
}

func askCodex(model outbound.ChatModel, text string) (models.ChatResponse, error) {
	return model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: text}}})
}

// The answer is the last message the CLI writes to its output file.
func TestCodexChatReadsTheAnswerTheCLIWrites(t *testing.T) {
	binary, _ := fakeCodexBinary(t)

	answer, err := askCodex(codexModel(t, api.CodexConfig{Binary: binary}), "hello")

	require.NoError(t, err)
	assert.Equal(t, "fake codex reply", answer.Text)
	assert.Equal(t, models.StopEnd, answer.Stop)
}

// The call runs read-only, ephemeral, with its tools, user config and rules off, in an empty folder, and with no API key.
func TestCodexChatRunsReadOnlyInAnEmptyFolderWithoutKeys(t *testing.T) {
	binary, home := fakeCodexBinary(t)
	t.Setenv("OPENAI_API_KEY", "sk-leak")
	t.Setenv("CODEX_API_KEY", "sk-leak")

	_, err := askCodex(codexModel(t, api.CodexConfig{Binary: binary}), "hello")

	require.NoError(t, err)
	record, err := os.ReadFile(filepath.Join(home, "last-exec.txt"))
	require.NoError(t, err)
	text := string(record)
	for _, flag := range []string{"[exec]", "[--ephemeral]", "[--ignore-user-config]", "[--ignore-rules]", "[--sandbox=read-only]", "[--web-search=disabled]", "[--disable=shell_tool]", "[--model=gpt-5]"} {
		assert.Contains(t, text, flag)
	}
	assert.NotContains(t, text, "OPENAI_API_KEY=", "no API key reaches the CLI")
	assert.NotContains(t, text, "CODEX_API_KEY=", "no API key reaches the CLI")
	assert.NotContains(t, text, "sk-leak")
	assert.Contains(t, text, "CODEX_HOME="+home, "the user's own login is still found")
	assert.NotContains(t, text, repoRoot(t), "the CLI does not run in the repository")
}

// A call that does not answer in time is killed and reported as a timeout.
func TestCodexChatStopsAtTheTimeout(t *testing.T) {
	binary, _ := fakeCodexBinary(t)
	started := time.Now()

	_, err := askCodex(codexModel(t, api.CodexConfig{Binary: binary, Timeout: 300 * time.Millisecond}), "HANG")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not answer within")
	assert.Less(t, time.Since(started), 10*time.Second)
}

// Without a login the CLI says so: the answer is the sign-in message, never the CLI's own output.
func TestCodexChatWithoutALoginSaysToSignIn(t *testing.T) {
	binary, home := fakeCodexBinary(t)
	require.NoError(t, os.Remove(filepath.Join(home, "session")))

	_, err := askCodex(codexModel(t, api.CodexConfig{Binary: binary}), "hello")

	require.ErrorIs(t, err, api.ErrCodexNotSignedIn)
}

// A failed call whose stderr echoes the conversation, with the words of the sign-in message in it, is a failed call: only a
// line that starts with the CLI's own "Not logged in" is a missing login.
func TestCodexChatFailureEchoedOnStderrIsNotAMissingLogin(t *testing.T) {
	binary, _ := fakeCodexBinary(t)

	_, err := askCodex(codexModel(t, api.CodexConfig{Binary: binary}), "ECHOFAIL Not logged in. Run `codex login` to continue")

	require.Error(t, err)
	assert.NotErrorIs(t, err, api.ErrCodexNotSignedIn)
	assert.Contains(t, err.Error(), "exited with status 1")
}

// Without the binary the call is refused before any process starts.
func TestCodexChatWithoutTheBinaryIsNotInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	_, err := askCodex(codexModel(t, api.CodexConfig{}), "hello")

	require.ErrorIs(t, err, api.ErrCodexNotInstalled)
}

// Calls share the concurrency limit: with one slot the second call waits for the first (each SLEEP takes one second).
func TestCodexChatCallsShareTheConcurrencyLimit(t *testing.T) {
	binary, _ := fakeCodexBinary(t)
	model := codexModel(t, api.CodexConfig{Binary: binary, MaxConcurrent: 1})
	started := time.Now()
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := askCodex(model, "SLEEP")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		require.NoError(t, err)
	}
	assert.GreaterOrEqual(t, time.Since(started), 2*time.Second, "the second call waited for the first")
}

// lookupTool is the one tool of the emulated tool-call tests.
func lookupTool() []models.ToolDefinition {
	return []models.ToolDefinition{{Name: "lookup", Description: "Looks things up", Schema: json.RawMessage(`{"type":"object"}`)}}
}

// The codex chat emulates tool calls in its text, as claude-code does: a reply that is the tool-call object returns the calls
// to run, and the result of the call goes back in the next prompt as a tool result.
func TestCodexChatEmulatedToolCallRoundTrip(t *testing.T) {
	binary, home := fakeCodexBinary(t)
	model := codexModel(t, api.CodexConfig{Binary: binary})
	tools := lookupTool()
	ctx := context.Background()

	first, err := model.Complete(ctx, models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "EMIT-TOOL-CALLS busca x"}}, Tools: tools,
	})
	require.NoError(t, err)
	require.Len(t, first.ToolCalls, 1)
	assert.Equal(t, "lookup", first.ToolCalls[0].Name)
	assert.JSONEq(t, `{"q":"x"}`, string(first.ToolCalls[0].Arguments))
	assert.NotEmpty(t, first.ToolCalls[0].ID)
	assert.Equal(t, models.StopToolUse, first.Stop)
	assert.Empty(t, first.Text)

	second, err := model.Complete(ctx, models.ChatRequest{
		Messages: []models.ChatMessage{
			{Role: models.RoleUser, Content: "EMIT-TOOL-CALLS busca x"},
			{Role: models.RoleAssistant, ToolCalls: first.ToolCalls},
			{Role: models.RoleTool, ToolCallID: first.ToolCalls[0].ID, ToolName: "lookup", Content: "42"},
		},
		Tools: tools,
	})
	require.NoError(t, err)
	assert.Equal(t, "fake codex reply", second.Text)
	assert.Empty(t, second.ToolCalls)
	assert.Equal(t, models.StopEnd, second.Stop)

	prompt, err := os.ReadFile(filepath.Join(home, "last-prompt.txt"))
	require.NoError(t, err)
	assert.Contains(t, string(prompt), `"role":"tool_result"`)
	assert.Contains(t, string(prompt), `"tool":"lookup"`)
	assert.Contains(t, string(prompt), `"content":"42"`)
}

// A reply may carry up to eight emulated tool calls: eight are returned, and the limit is the one of claude-code.
func TestCodexChatAcceptsEightEmulatedToolCallsInOneReply(t *testing.T) {
	binary, _ := fakeCodexBinary(t)
	model := codexModel(t, api.CodexConfig{Binary: binary})

	response, err := model.Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "EMIT-EIGHT"}}, Tools: lookupTool(),
	})

	require.NoError(t, err)
	assert.Len(t, response.ToolCalls, 8)
	assert.Equal(t, models.StopToolUse, response.Stop)
}

// A reply with more than eight emulated tool calls is refused as a response error: none of its calls is returned to run.
func TestCodexChatRefusesMoreThanEightEmulatedToolCallsInOneReply(t *testing.T) {
	binary, _ := fakeCodexBinary(t)
	model := codexModel(t, api.CodexConfig{Binary: binary})

	response, err := model.Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "EMIT-TOO-MANY"}}, Tools: lookupTool(),
	})

	require.ErrorIs(t, err, berrors.ErrProviderResponse)
	assert.Contains(t, err.Error(), "9 tool calls, more than the 8 allowed in one reply")
	assert.Empty(t, response.ToolCalls, "no call of a refused reply is returned to run")
}

// A failed call says why, in a fixed reason of its own: the reason is matched on the CLI's error line and the line is never
// returned, so the prompt the line repeats does not reach the error.
func TestCodexChatFailureNamesItsReasonWithoutTheLine(t *testing.T) {
	binary, _ := fakeCodexBinary(t)
	model := codexModel(t, api.CodexConfig{Binary: binary})
	for _, tc := range []struct {
		prompt string
		reason string
	}{
		{"FAILRATE", "rate limit reached"},
		{"FAILQUOTA", "quota or usage limit reached"},
		{"FAILMODEL", "the model is unknown or not available"},
		{"FAILFLAG", "the CLI rejected a flag"},
	} {
		_, err := askCodex(model, tc.prompt+" sk-secret-in-prompt")

		require.Error(t, err, tc.prompt)
		assert.Contains(t, err.Error(), tc.reason, tc.prompt)
		assert.Contains(t, err.Error(), "exit status 1", tc.prompt)
		assert.NotContains(t, err.Error(), "sk-secret-in-prompt", "%s: the prompt is never echoed", tc.prompt)
		assert.NotContains(t, err.Error(), "While answering", "%s: the CLI's line is never returned", tc.prompt)
		assert.Less(t, len(err.Error()), 300, "%s: the reason is bounded", tc.prompt)
		assert.NotErrorIs(t, err, api.ErrCodexNotSignedIn)
	}
}

// The conversation the CLI echoes on a failed call may carry a reason's words in the middle of a line: only the CLI's own error
// line counts, so the echo is a plain failure with its status.
func TestCodexChatEchoedReasonWordsAreNotAReason(t *testing.T) {
	binary, _ := fakeCodexBinary(t)

	_, err := askCodex(codexModel(t, api.CodexConfig{Binary: binary}), "ECHOFAIL rate limit and quota and unexpected argument")

	require.Error(t, err)
	assert.NotContains(t, err.Error(), "rate limit reached")
	assert.Contains(t, err.Error(), "exited with status 1")
}
