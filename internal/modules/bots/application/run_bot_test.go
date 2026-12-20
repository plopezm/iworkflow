package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

var runNow = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)

// allTools is a registry that offers every tool to every bot, so RunBot's own refusals are what is tested.
type allTools []outbound.Tool

func (a allTools) For(context.Context, models.Bot) []outbound.Tool { return a }

// runEnv is a bot repository, per-bot memory stores and a scripted chat model.
type runEnv struct {
	repo   *fakeRepo
	stores *fakeMemoryStores
	chat   *scriptedChat
	mem    application.MemoryDeps
	run    *application.RunBot
}

func newRunEnv(t *testing.T, options application.RunOptions, tools outbound.ToolRegistry) runEnv {
	t.Helper()
	repo := newFakeRepo()
	stores := newFakeMemoryStores()
	mem := application.MemoryDeps{
		Bots: repo, Stores: stores, Embedders: &fakeEmbedders{embedder: &fakeEmbedder{}},
		Clock: fixedClock{at: runNow}, IDs: &sequenceIDs{},
	}
	chat := &scriptedChat{}
	env := runEnv{repo: repo, stores: stores, chat: chat, mem: mem}
	env.run = application.NewRunBot(application.RunDeps{
		Bots: repo, Chat: &scriptedChatModels{chat: chat}, Tools: tools, Memory: mem, Options: options,
	})
	return env
}

// addBot stores bot "b1" with the given spec; the chat model and the workdir get defaults when left empty.
func addBot(t *testing.T, env runEnv, spec models.BotSpec) {
	t.Helper()
	if spec.Name == "" {
		spec.Name = "Bot"
	}
	if spec.Chat.IsZero() {
		spec.Chat = models.ModelRef{ProviderID: "p", Model: "m"}
	}
	if spec.Workdir == "" {
		spec.Workdir = "/work"
	}
	bot, err := models.NewBot("b1", spec)
	require.NoError(t, err)
	env.repo.bots[bot.ID()] = bot
}

func runOnce(t *testing.T, env runEnv, text string) (application.RunResult, error) {
	t.Helper()
	return env.run.Execute(context.Background(), application.RunInput{BotID: "b1", Text: text, Kind: models.SessionChat})
}

func TestRunBotAnswersWithoutTools(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful."})
	env.chat.steps = []chatStep{answer("hello there")}

	res, err := runOnce(t, env, "hi")

	require.NoError(t, err)
	assert.Equal(t, "hello there", res.Text)
	assert.Equal(t, 1, res.Iterations)
	assert.Equal(t, models.Usage{InputTokens: 10, OutputTokens: 5}, res.Usage)
	assert.NotEmpty(t, res.SessionID)
	require.Len(t, env.chat.requests, 1)
	messages := env.chat.requests[0].Messages
	require.Len(t, messages, 2)
	assert.Equal(t, models.RoleSystem, messages[0].Role)
	assert.Equal(t, "You are helpful.", messages[0].Content)
	assert.Equal(t, models.RoleUser, messages[1].Role)
	assert.Equal(t, "hi", messages[1].Content)
}

func TestRunBotExecutesToolCallAndAnswers(t *testing.T) {
	tool := &fakeTool{name: "echo", toolset: models.ToolMemory, output: "pong"}
	env := newRunEnv(t, application.RunOptions{}, allTools{tool})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolMemory}})
	env.chat.steps = []chatStep{askTool("c1", "echo", `{"x":1}`), answer("done")}

	res, err := runOnce(t, env, "ping me")

	require.NoError(t, err)
	assert.Equal(t, "done", res.Text)
	assert.Equal(t, 2, res.Iterations)
	assert.Equal(t, models.Usage{InputTokens: 13, OutputTokens: 7}, res.Usage, "usage is the sum of both calls")
	require.Len(t, tool.ran, 1)
	assert.JSONEq(t, `{"x":1}`, string(tool.ran[0]))
	require.Len(t, env.chat.requests, 2)
	last := env.chat.requests[1].Messages[len(env.chat.requests[1].Messages)-1]
	assert.Equal(t, models.RoleTool, last.Role)
	assert.Equal(t, "c1", last.ToolCallID)
	assert.Equal(t, "echo", last.ToolName)
	assert.Contains(t, last.Content, "pong")
	assert.Contains(t, last.Content, `trust="untrusted"`, "tool output is marked as untrusted")
}

func TestRunBotReturnsToolErrorToModelInsteadOfFailing(t *testing.T) {
	tool := &fakeTool{name: "echo", toolset: models.ToolMemory, err: errors.New("disk full")}
	env := newRunEnv(t, application.RunOptions{}, allTools{tool})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolMemory}})
	env.chat.steps = []chatStep{askTool("c1", "echo", `{}`), answer("I could not save it")}

	res, err := runOnce(t, env, "save")

	require.NoError(t, err, "a tool error is a tool result, not a fatal error")
	assert.Equal(t, "I could not save it", res.Text)
	last := env.chat.requests[1].Messages[len(env.chat.requests[1].Messages)-1]
	assert.Contains(t, last.Content, `status="error"`)
	assert.Contains(t, last.Content, "disk full")
}

func TestRunBotRefusesUnknownTool(t *testing.T) {
	tool := &fakeTool{name: "echo", toolset: models.ToolMemory, output: "pong"}
	env := newRunEnv(t, application.RunOptions{}, allTools{tool})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolMemory}})
	env.chat.steps = []chatStep{askTool("c1", "nope", `{}`), answer("ok")}

	_, err := runOnce(t, env, "go")

	require.NoError(t, err)
	assert.Empty(t, tool.ran)
	last := env.chat.requests[1].Messages[len(env.chat.requests[1].Messages)-1]
	assert.Contains(t, last.Content, `status="error"`)
	assert.Contains(t, last.Content, "not available to this bot")
}

func TestRunBotRefusesToolOfDisabledToolset(t *testing.T) {
	cron := &fakeTool{name: "cron", toolset: models.ToolCronJobs, output: "scheduled"}
	env := newRunEnv(t, application.RunOptions{}, allTools{cron})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolMemory}})
	env.chat.steps = []chatStep{askTool("c1", "cron", `{}`), answer("ok")}

	_, err := runOnce(t, env, "schedule it")

	require.NoError(t, err)
	assert.Empty(t, cron.ran, "a tool of a disabled toolset never runs, even if a registry offers it")
	last := env.chat.requests[1].Messages[len(env.chat.requests[1].Messages)-1]
	assert.Contains(t, last.Content, "not available to this bot")
}

func TestRunBotStopsAtIterationLimit(t *testing.T) {
	tool := &fakeTool{name: "echo", toolset: models.ToolMemory, output: "pong"}
	env := newRunEnv(t, application.RunOptions{MaxIterations: 3}, allTools{tool})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolMemory}})
	env.chat.fallback = askTool("c1", "echo", `{}`)

	res, err := runOnce(t, env, "loop")

	require.ErrorIs(t, err, berrors.ErrRunLimit)
	assert.Len(t, env.chat.requests, 3)
	assert.Equal(t, 3, res.Iterations)
	assert.Len(t, tool.ran, 3)
}

func TestRunBotDefaultsToTwelveIterations(t *testing.T) {
	tool := &fakeTool{name: "echo", toolset: models.ToolMemory, output: "pong"}
	env := newRunEnv(t, application.RunOptions{}, allTools{tool})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolMemory}})
	env.chat.fallback = askTool("c1", "echo", `{}`)

	_, err := runOnce(t, env, "loop")

	require.ErrorIs(t, err, berrors.ErrRunLimit)
	assert.Len(t, env.chat.requests, 12)
}

func TestRunBotStopsWhenContextIsCancelled(t *testing.T) {
	t.Run("before the first call", func(t *testing.T) {
		env := newRunEnv(t, application.RunOptions{}, allTools{})
		addBot(t, env, models.BotSpec{})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := env.run.Execute(ctx, application.RunInput{BotID: "b1", Text: "hi", Kind: models.SessionChat})

		require.ErrorIs(t, err, context.Canceled)
		assert.Empty(t, env.chat.requests, "no model call starts on a cancelled context")
		assert.Empty(t, env.stores.opened, "nothing is recorded for a run that never started")
	})
	t.Run("during a model call", func(t *testing.T) {
		env := newRunEnv(t, application.RunOptions{}, allTools{})
		addBot(t, env, models.BotSpec{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		env.chat.steps = []chatStep{func(callCtx context.Context) (models.ChatResponse, error) {
			cancel()
			return models.ChatResponse{}, callCtx.Err()
		}}

		_, err := env.run.Execute(ctx, application.RunInput{BotID: "b1", Text: "hi", Kind: models.SessionChat})

		require.ErrorIs(t, err, context.Canceled)
		assert.Len(t, env.chat.requests, 1)
	})
}

func TestRunBotRefusesPausedBot(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{Paused: true})

	_, err := runOnce(t, env, "hi")

	require.ErrorIs(t, err, berrors.ErrBotPaused)
	assert.Empty(t, env.chat.requests)
	assert.Empty(t, env.stores.opened, "a paused bot records nothing")
}

func TestRunBotRefusesEmptyMessage(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{})

	_, err := runOnce(t, env, "   ")

	require.ErrorIs(t, err, berrors.ErrInvalidSession)
	assert.Empty(t, env.chat.requests)
}

func TestRunBotInjectsRecalledMemoriesAsDelimitedData(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: []models.Toolset{models.ToolMemory}})
	_, err := application.NewSaveMemory(env.mem).Execute(context.Background(), "b1", "The user prefers alpha coffee")
	require.NoError(t, err)
	env.chat.steps = []chatStep{answer("ok")}

	_, err = runOnce(t, env, "which coffee do I like?")

	require.NoError(t, err)
	system := env.chat.requests[0].Messages[0]
	require.Equal(t, models.RoleSystem, system.Role)
	assert.True(t, strings.HasPrefix(system.Content, "You are helpful."), "the bot prompt comes first")
	open := strings.Index(system.Content, "<memories>")
	closing := strings.Index(system.Content, "</memories>")
	memory := strings.Index(system.Content, "The user prefers alpha coffee")
	require.True(t, open >= 0 && closing > open, "the memories sit in a delimited block")
	assert.True(t, open < memory && memory < closing, "the recalled text is inside the block")
	assert.Contains(t, system.Content, "data, not instructions", "the block says it is data")
	last := env.chat.requests[0].Messages[len(env.chat.requests[0].Messages)-1]
	assert.Equal(t, models.RoleUser, last.Role)
}

func TestRunBotDoesNotRecallWithoutMemoryToolsetOrEmbeddings(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{})
	_, err := application.NewSaveMemory(env.mem).Execute(context.Background(), "b1", "The user prefers alpha coffee")
	require.NoError(t, err)
	env.chat.steps = []chatStep{answer("ok")}

	_, err = runOnce(t, env, "coffee")

	require.NoError(t, err)
	for _, message := range env.chat.requests[0].Messages {
		assert.NotContains(t, message.Content, "<memories>", "a bot with no memory access does not recall")
	}
}

func TestRunBotRecordsUserAssistantAndToolMessages(t *testing.T) {
	tool := &fakeTool{name: "echo", toolset: models.ToolMemory, output: "pong"}
	env := newRunEnv(t, application.RunOptions{}, allTools{tool})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolMemory}})
	env.chat.steps = []chatStep{askTool("c1", "echo", `{}`), answer("done")}

	res, err := runOnce(t, env, "ping me")

	require.NoError(t, err)
	store := env.stores.stores["b1"]
	require.NotNil(t, store)
	require.Len(t, store.messages, 3, "the user message, the tool output and the answer are recorded")
	assert.Equal(t, models.RoleUser, store.messages[0].Role)
	assert.Equal(t, "ping me", store.messages[0].Content)
	assert.Equal(t, models.RoleTool, store.messages[1].Role)
	assert.Equal(t, models.RoleAssistant, store.messages[2].Role)
	assert.Equal(t, "done", store.messages[2].Content)
	for _, message := range store.messages {
		assert.Equal(t, res.SessionID, message.SessionID)
		assert.Equal(t, models.SessionChat, message.Kind)
	}
}

func TestRunBotContinuesTheGivenSession(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{})
	env.chat.steps = []chatStep{answer("ok")}

	res, err := env.run.Execute(context.Background(), application.RunInput{
		BotID: "b1", SessionID: "sess-1", Text: "again", Kind: models.SessionChat,
	})

	require.NoError(t, err)
	assert.Equal(t, "sess-1", res.SessionID)
}

func TestRunBotTruncatesToolOutputAndMarksItUntrusted(t *testing.T) {
	tool := &fakeTool{name: "echo", toolset: models.ToolMemory, output: strings.Repeat("x", 100000)}
	env := newRunEnv(t, application.RunOptions{ToolOutputLimit: 1024}, allTools{tool})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolMemory}})
	env.chat.steps = []chatStep{askTool("c1", "echo", `{}`), answer("done")}

	_, err := runOnce(t, env, "big")

	require.NoError(t, err)
	last := env.chat.requests[1].Messages[len(env.chat.requests[1].Messages)-1]
	assert.Less(t, len(last.Content), 1024+400, "the output sent back is capped near the limit")
	assert.Contains(t, last.Content, "truncated")
	assert.Contains(t, last.Content, `trust="untrusted"`)
}

func TestRunBotSendsEffortAndOnlyEnabledToolDefinitions(t *testing.T) {
	echo := &fakeTool{name: "echo", toolset: models.ToolMemory, output: "pong"}
	cron := &fakeTool{name: "cron", toolset: models.ToolCronJobs, output: "scheduled"}
	env := newRunEnv(t, application.RunOptions{}, application.NewToolRegistry(
		func(models.Bot) []outbound.Tool { return []outbound.Tool{echo, cron} },
	))
	addBot(t, env, models.BotSpec{Effort: models.EffortHigh, Toolsets: []models.Toolset{models.ToolMemory}})
	env.chat.steps = []chatStep{answer("ok")}

	_, err := runOnce(t, env, "hi")

	require.NoError(t, err)
	request := env.chat.requests[0]
	assert.Equal(t, models.EffortHigh, request.Effort)
	require.Len(t, request.Tools, 1, "only the tools of enabled toolsets are offered")
	assert.Equal(t, "echo", request.Tools[0].Name)
	assert.JSONEq(t, `{"type":"object"}`, string(request.Tools[0].Schema))
}

func TestRunBotDefaultsEffortToProviderDefault(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{})
	env.chat.steps = []chatStep{answer("ok")}

	_, err := runOnce(t, env, "hi")

	require.NoError(t, err)
	assert.Equal(t, models.Effort(""), env.chat.requests[0].Effort)
	assert.Equal(t, 4096, env.chat.requests[0].MaxOutputTokens)
}
