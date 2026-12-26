package api_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
)

func TestClaudeCodePlainAnswerRunsTheLockedCLIWithThePromptOnStdin(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-must-not-leak")
	t.Setenv("HOME", "/home/login-owner")
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, "Hola", false)}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")

	answer, err := model.Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{
			{Role: models.RoleSystem, Content: "Eres Ana."},
			{Role: models.RoleUser, Content: "¿qué tal?"},
		},
		Effort: models.EffortLow,
	})

	require.NoError(t, err)
	assert.Equal(t, "Hola", answer.Text)
	assert.Equal(t, models.StopEnd, answer.Stop)
	assert.Empty(t, answer.ToolCalls)
	assert.Equal(t, models.Usage{InputTokens: 12, OutputTokens: 7}, answer.Usage)

	calls := fake.calls(t)
	require.Len(t, calls, 1)
	call := calls[0]
	assert.Contains(t, call.Argv, "--model=sonnet")
	assert.Contains(t, call.Argv, "--effort=low")
	assert.Contains(t, call.Argv, "--tools")
	assert.Contains(t, call.Argv, "--safe-mode")
	assert.Contains(t, call.Argv, "--system-prompt=Eres Ana.", "the bot's system prompt replaces the default one")
	assert.NotContains(t, call.Argv, "¿qué tal?", "the user text never travels in argv")
	assert.Contains(t, call.Stdin, "¿qué tal?", "the user text goes on stdin")
	assert.NotContains(t, call.Stdin, "Eres Ana.", "the system prompt is not repeated in the conversation")

	assert.NotContains(t, call.Env, "ANTHROPIC_API_KEY", "a key in the environment is never passed on: the login must be the one used")
	assert.Equal(t, "/home/login-owner", call.Env["HOME"], "HOME stays, so the CLI finds the login")

	assert.NotEmpty(t, call.Cwd)
	assert.NotEqual(t, mustGetwd(t), call.Cwd, "the CLI never runs in the repository or the bot's folder")
	_, statErr := os.Stat(call.Cwd)
	assert.True(t, os.IsNotExist(statErr), "the empty working folder is removed after the call")
}

func TestToolCallRoundTripReturnsTheResultAsAToolResult(t *testing.T) {
	fake := newFakeClaude(t, fakeConfig{Replies: []string{
		envelope(t, `{"tool_calls":[{"name":"lookup","arguments":{"q":"x"}}]}`, false),
		envelope(t, "La respuesta es 42", false),
	}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")
	tools := []models.ToolDefinition{{
		Name: "lookup", Description: "Busca", Schema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`),
	}}
	ctx := context.Background()

	first, err := model.Complete(ctx, models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "busca x"}}, Tools: tools,
	})
	require.NoError(t, err)
	require.Len(t, first.ToolCalls, 1)
	assert.Equal(t, "lookup", first.ToolCalls[0].Name)
	assert.JSONEq(t, `{"q":"x"}`, string(first.ToolCalls[0].Arguments))
	assert.NotEmpty(t, first.ToolCalls[0].ID)
	assert.Equal(t, models.StopToolUse, first.Stop)

	second, err := model.Complete(ctx, models.ChatRequest{
		Messages: []models.ChatMessage{
			{Role: models.RoleUser, Content: "busca x"},
			{Role: models.RoleAssistant, ToolCalls: first.ToolCalls},
			{Role: models.RoleTool, ToolCallID: first.ToolCalls[0].ID, ToolName: "lookup", Content: "42"},
		},
		Tools: tools,
	})
	require.NoError(t, err)
	assert.Equal(t, "La respuesta es 42", second.Text)
	assert.Empty(t, second.ToolCalls)

	calls := fake.calls(t)
	require.Len(t, calls, 2)
	assert.Contains(t, calls[1].Stdin, `"role":"tool_result"`)
	assert.Contains(t, calls[1].Stdin, `"tool":"lookup"`)
	assert.Contains(t, calls[1].Stdin, `"content":"42"`)
	assert.Contains(t, calls[1].Stdin, `{"name":"lookup","arguments":{"q":"x"}}`, "the earlier call goes back with its arguments")
}

func TestUnknownToolIsNeverExecutedAndTheReplyStaysText(t *testing.T) {
	raw := `{"tool_calls":[{"name":"rm_rf","arguments":{"path":"/"}}]}`
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, raw, false)}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")

	answer, err := model.Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "limpia"}},
		Tools:    []models.ToolDefinition{{Name: "lookup", Schema: json.RawMessage(`{"type":"object"}`)}},
	})

	require.NoError(t, err)
	assert.Empty(t, answer.ToolCalls, "a tool the request did not offer is never returned to run")
	assert.Equal(t, raw, answer.Text)
}

func TestMalformedToolJSONDegradesToText(t *testing.T) {
	raw := `Voy a buscar. {"tool_calls":[{"name":"lookup",`
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, raw, false)}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")

	answer, err := model.Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "busca"}},
		Tools:    []models.ToolDefinition{{Name: "lookup", Schema: json.RawMessage(`{"type":"object"}`)}},
	})

	require.NoError(t, err)
	assert.Empty(t, answer.ToolCalls)
	assert.Equal(t, raw, answer.Text)
}

func TestAnswerAsAMessageListIsRead(t *testing.T) {
	list := "[{\"type\":\"system\",\"subtype\":\"init\"},{\"type\":\"assistant\"}," + envelope(t, "desde lista", false) + "]"
	fake := newFakeClaude(t, fakeConfig{Replies: []string{list}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")

	answer, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})

	require.NoError(t, err)
	assert.Equal(t, "desde lista", answer.Text)
}

func TestNotSignedInIsAClearErrorAndStderrStaysOut(t *testing.T) {
	fake := newFakeClaude(t, fakeConfig{
		Replies: []string{envelope(t, "Not logged in · Please run /login", true)},
		Exit:    1,
		Stderr:  "auth failure detail SECRET-42",
	})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")

	_, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})

	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrProviderRequest)
	assert.ErrorIs(t, err, api.ErrClaudeCodeNotSignedIn)
	assert.Contains(t, err.Error(), "/login", "the message says how to sign in")
	assert.NotContains(t, err.Error(), "SECRET-42", "stderr is never echoed")
}

func TestMissingBinaryNamesInstallAndSignIn(t *testing.T) {
	model := claudeCodeModel(t, api.ClaudeCodeConfig{LookPath: func(string) (string, error) {
		return "", exec.ErrNotFound
	}}, "sonnet")

	_, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})

	assert.ErrorIs(t, err, api.ErrClaudeCodeNotInstalled)
	assert.Contains(t, err.Error(), "install")
	assert.Contains(t, err.Error(), "/login")
}

func TestDefaultBinaryIsFoundOnThePathAsClaude(t *testing.T) {
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, "ok", false)}})
	var looked []string
	model := claudeCodeModel(t, api.ClaudeCodeConfig{LookPath: func(name string) (string, error) {
		looked = append(looked, name)
		return fake.path, nil
	}}, "sonnet")

	answer, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})

	require.NoError(t, err)
	assert.Equal(t, "ok", answer.Text)
	assert.Equal(t, []string{"claude"}, looked)
}

func TestNonZeroExitReportsOnlyTheStatus(t *testing.T) {
	fake := newFakeClaude(t, fakeConfig{Exit: 3, Stderr: "boom with sk-leak-XYZ"})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")

	_, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})

	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrProviderRequest)
	assert.Contains(t, err.Error(), "status 3")
	assert.NotContains(t, err.Error(), "sk-leak-XYZ")
}

func TestNonJSONOutputIsAResponseError(t *testing.T) {
	fake := newFakeClaude(t, fakeConfig{Replies: []string{"not json at all"}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")

	_, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})

	assert.ErrorIs(t, err, berrors.ErrProviderResponse)
}

func TestTimeoutKillsTheCallAndSaysSo(t *testing.T) {
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, "tarde", false)}, Sleep: 10})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path, Timeout: 400 * time.Millisecond}, "sonnet")

	started := time.Now()
	_, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})

	require.Error(t, err)
	assert.ErrorIs(t, err, berrors.ErrProviderRequest)
	assert.Contains(t, err.Error(), "did not answer")
	assert.Less(t, time.Since(started), 5*time.Second, "the call is killed at the timeout, not when the fake would have finished")
}

func TestCallerCancelStopsTheCall(t *testing.T) {
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, "tarde", false)}, Sleep: 10})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	started := time.Now()
	_, err := model.Complete(ctx, models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})

	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(started), 5*time.Second)
}

func TestOutputBeyondTheCapIsRefused(t *testing.T) {
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, strings.Repeat("x", 500), false)}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path, MaxOutputBytes: 64}, "sonnet")

	_, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})

	assert.ErrorIs(t, err, berrors.ErrProviderResponse)
	assert.Contains(t, err.Error(), "exceeds")
}

// TestConcurrencyIsCappedAtTheConfiguredSlots: four calls at once with two slots never run more than two processes.
func TestConcurrencyIsCappedAtTheConfiguredSlots(t *testing.T) {
	events := t.TempDir() + "/events.log"
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, "ok", false)}, Sleep: 0.4, Events: events})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path, MaxConcurrent: 2}, "sonnet")

	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}})
		}(i)
	}
	wg.Wait()

	for _, err := range errs {
		require.NoError(t, err)
	}
	assert.Equal(t, 2, maxOverlap(t, events), "two calls run at once, never more")
}

// TestCallWaitingForASlotStopsWhenCancelled: with one slot taken, a cancelled call never starts a process.
func TestCallWaitingForASlotStopsWhenCancelled(t *testing.T) {
	events := t.TempDir() + "/events.log"
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, "ok", false)}, Sleep: 1, Events: events})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path, MaxConcurrent: 1}, "sonnet")
	holder := make(chan error, 1)
	go func() {
		_, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "uno"}}})
		holder <- err
	}()
	waitForLine(t, events, "start")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, err := model.Complete(ctx, models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "dos"}}})

	assert.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, <-holder)
	assert.Len(t, fake.calls(t), 1, "the cancelled call never started a process")
}

func TestEffortOutsideTheLevelsIsRefusedBeforeAnyProcess(t *testing.T) {
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, "ok", false)}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")

	_, err := model.Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}}, Effort: models.Effort("xhigh"),
	})

	assert.ErrorIs(t, err, berrors.ErrInvalidBot)
	assert.Empty(t, fake.calls(t))
}

func TestOversizedSystemPromptIsRefusedBeforeAnyProcess(t *testing.T) {
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, "ok", false)}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")

	_, err := model.Complete(context.Background(), models.ChatRequest{Messages: []models.ChatMessage{
		{Role: models.RoleSystem, Content: strings.Repeat("s", 200<<10)},
		{Role: models.RoleUser, Content: "hola"},
	}})

	assert.ErrorIs(t, err, berrors.ErrInvalidBot)
	assert.Empty(t, fake.calls(t), "argv has a size limit, so a long system prompt is refused, not run")
}

// maxOverlap reads the start and end lines the fake wrote and returns the most calls running at the same time.
func maxOverlap(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	running, most := 0, 0
	for _, line := range strings.Fields(string(data)) {
		switch line {
		case "start":
			running++
			most = max(most, running)
		case "end":
			running--
		}
	}
	return most
}

// waitForLine waits until the file has a line with the given text, or fails after five seconds.
func waitForLine(t *testing.T, path string, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no %q line in %s", want, path)
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	return dir
}

func TestEmptyResultIsAResponseError(t *testing.T) {
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, "  ", false)}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")

	_, err := model.Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "hola"}},
	})

	require.ErrorIs(t, err, berrors.ErrProviderResponse)
}

func TestTooManyEmulatedToolCallsIsAResponseError(t *testing.T) {
	call := `{"name":"lookup","arguments":{}}`
	raw := `{"tool_calls":[` + strings.Repeat(call+",", 8) + call + `]}`
	fake := newFakeClaude(t, fakeConfig{Replies: []string{envelope(t, raw, false)}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")

	_, err := model.Complete(context.Background(), models.ChatRequest{
		Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "busca"}},
		Tools:    []models.ToolDefinition{{Name: "lookup", Schema: json.RawMessage(`{"type":"object"}`)}},
	})

	require.ErrorIs(t, err, berrors.ErrProviderResponse)
}

// TestNewControlToolsRoundTripThroughTheTextProtocol checks that the tools of the bot control surface (cronjob_manage, skill_manage,
// integrations, tasks) reach the claude-code prompt with their schemas, that a call to one of them comes back as a tool call with
// its arguments, and that a call to a tool the bot was not offered is dropped (the reply stays text).
func TestNewControlToolsRoundTripThroughTheTextProtocol(t *testing.T) {
	cronSchema := `{"type":"object","properties":{"action":{"type":"string","enum":["list","create","edit","pause","resume","run_now","stop","delete"]},` +
		`"skills":{"type":"array","items":{"type":"string"},"maxItems":10}},"required":["action"]}`
	integrationsSchema := `{"type":"object","properties":{"action":{"type":"string","enum":["list","run"]},"integration":{"type":"string"},` +
		`"operation":{"type":"string"},"arguments":{"type":"object"}},"required":["action"]}`
	tools := []models.ToolDefinition{
		{Name: "cronjob_manage", Description: "Schedules", Schema: json.RawMessage(cronSchema)},
		{Name: "skill_manage", Description: "Skills", Schema: json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":["create","edit","delete"]}},"required":["action","name"]}`)},
		{Name: "integrations", Description: "Integrations", Schema: json.RawMessage(integrationsSchema)},
		{Name: "tasks", Description: "Tasks", Schema: json.RawMessage(`{"type":"object","properties":{"action":{"type":"string"},"task_id":{"type":"string"}},"required":["action"]}`)},
	}
	fake := newFakeClaude(t, fakeConfig{Replies: []string{
		envelope(t, `{"tool_calls":[{"name":"integrations","arguments":{"action":"run","integration":"mcp_x","operation":"echo","arguments":{"text":"hola"}}}]}`, false),
		envelope(t, `{"tool_calls":[{"name":"knowledge","arguments":{"action":"list"}}]}`, false),
		envelope(t, "Listo", false),
	}})
	model := claudeCodeModel(t, api.ClaudeCodeConfig{Binary: fake.path}, "sonnet")
	ctx := context.Background()

	first, err := model.Complete(ctx, models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "escribe"}}, Tools: tools})
	require.NoError(t, err)
	require.Len(t, first.ToolCalls, 1)
	assert.Equal(t, "integrations", first.ToolCalls[0].Name)
	assert.JSONEq(t, `{"action":"run","integration":"mcp_x","operation":"echo","arguments":{"text":"hola"}}`, string(first.ToolCalls[0].Arguments))
	assert.Equal(t, models.StopToolUse, first.Stop)

	// knowledge is not offered to this bot: the call is dropped and the reply is text, nothing runs.
	dropped, err := model.Complete(ctx, models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "lista"}}, Tools: tools})
	require.NoError(t, err)
	assert.Empty(t, dropped.ToolCalls, "a call to a tool that is not offered must never run")

	final, err := model.Complete(ctx, models.ChatRequest{Messages: []models.ChatMessage{{Role: models.RoleUser, Content: "fin"}}, Tools: tools})
	require.NoError(t, err)
	assert.Equal(t, "Listo", final.Text)

	calls := fake.calls(t)
	require.Len(t, calls, 3)
	for _, name := range []string{"cronjob_manage", "skill_manage", "integrations", "tasks"} {
		assert.Contains(t, calls[0].Stdin, `"name":"`+name+`"`, "the prompt offers "+name)
	}
	assert.Contains(t, calls[0].Stdin, `"enum":["list","create","edit","pause","resume","run_now","stop","delete"]`, "the schema of cronjob_manage reaches the model unchanged")
	assert.Contains(t, calls[0].Stdin, `"maxItems":10`)
}
