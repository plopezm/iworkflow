package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// probeTool is a tool that runs fn with the context of the call, so a test can see what the call sees.
type probeTool struct {
	name    string
	toolset models.Toolset
	err     error
	run     func(ctx context.Context)
}

func (p *probeTool) Name() string            { return p.name }
func (p *probeTool) Description() string     { return "probe " + p.name }
func (p *probeTool) Toolset() models.Toolset { return p.toolset }
func (p *probeTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }

func (p *probeTool) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	if p.run != nil {
		p.run(ctx)
	}
	if p.err != nil {
		return "", p.err
	}
	return "page text", nil
}

// webProbe is a web tool (toolset web) whose call returns page text.
func webProbe() *probeTool {
	return &probeTool{name: "web_fetch", toolset: models.ToolWeb}
}

// marked reports whether the fake store of the bot marks the session.
func marked(env runEnv, botID string, sessionID string) bool {
	store, ok := env.stores.stores[botID]
	return ok && store.webReads[sessionID]
}

// askTools is a step that asks for several tool calls in one model turn, in order.
func askTools(calls ...models.ToolCall) chatStep {
	return func(context.Context) (models.ChatResponse, error) {
		return models.ChatResponse{ToolCalls: calls, Stop: models.StopToolUse}, nil
	}
}

func TestRunBotMarksTheConversationAfterAWebTool(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{webProbe()})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolWeb}})
	env.chat.steps = []chatStep{askTool("c1", "web_fetch", `{"url":"https://a.example"}`), answer("done")}

	result, err := runOnce(t, env, "read the page")

	require.NoError(t, err)
	assert.True(t, marked(env, "b1", result.SessionID), "a web read marks the conversation it ran in")
}

func TestRunBotDoesNotMarkAConversationWithoutWebReads(t *testing.T) {
	fs := &probeTool{name: "read", toolset: models.ToolFS}
	env := newRunEnv(t, application.RunOptions{}, allTools{fs, webProbe()})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolFS, models.ToolWeb}})
	env.chat.steps = []chatStep{askTool("c1", "read", `{"path":"notes.txt"}`), answer("done")}

	result, err := runOnce(t, env, "read my notes")

	require.NoError(t, err)
	assert.False(t, marked(env, "b1", result.SessionID), "a file read is not a web read")
}

func TestRunBotDoesNotMarkWebToolsTheBotDoesNotHave(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{webProbe()})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolFS}})
	env.chat.steps = []chatStep{askTool("c1", "web_fetch", `{"url":"https://a.example"}`), answer("done")}

	result, err := runOnce(t, env, "read the page")

	require.NoError(t, err)
	assert.False(t, marked(env, "b1", result.SessionID), "a refused call never ran, so it read nothing")
}

func TestRunBotMarksAFailedWebReadToo(t *testing.T) {
	failing := webProbe()
	failing.err = errors.New("connection reset after the request was sent")
	env := newRunEnv(t, application.RunOptions{}, allTools{failing})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolWeb}})
	env.chat.steps = []chatStep{askTool("c1", "web_fetch", `{"url":"https://a.example"}`), answer("it failed")}

	result, err := runOnce(t, env, "read the page")

	require.NoError(t, err)
	assert.True(t, marked(env, "b1", result.SessionID), "a read that may have received content is marked (fail closed)")
}

func TestRunBotLaterTurnSeesTheMarkAndTheConversation(t *testing.T) {
	var (
		scope application.RunScope
		ok    bool
	)
	post := &probeTool{name: "http_request", toolset: models.ToolHTTP, run: func(ctx context.Context) {
		scope, ok = application.RunScopeOf(ctx)
	}}
	env := newRunEnv(t, application.RunOptions{}, allTools{webProbe(), post})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolWeb, models.ToolHTTP}})

	env.chat.steps = []chatStep{askTool("c1", "web_fetch", `{"url":"https://a.example"}`), answer("read it")}
	first, err := runOnce(t, env, "read the page")
	require.NoError(t, err)

	env.chat.steps = []chatStep{askTool("c2", "http_request", `{"url":"https://a.example","method":"POST"}`), answer("sent")}
	_, err = env.run.Execute(context.Background(), application.RunInput{
		BotID: "b1", SessionID: first.SessionID, Text: "now post it", Kind: models.SessionChat,
	})

	require.NoError(t, err)
	require.True(t, ok, "the tool call of a run sees the run's conversation")
	assert.Equal(t, "b1", scope.BotID)
	assert.Equal(t, first.SessionID, scope.SessionID, "a later turn of the same chat is the same conversation")
	assert.True(t, marked(env, "b1", first.SessionID), "the mark lasts for the later turns")
}

func TestRunBotMarksACronExecution(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{webProbe()})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolWeb}})
	env.chat.steps = []chatStep{askTool("c1", "web_fetch", `{"url":"https://a.example"}`), answer("checked")}

	result, err := env.run.Execute(context.Background(), application.RunInput{BotID: "b1", Text: "check the news", Kind: models.SessionCron})

	require.NoError(t, err)
	assert.True(t, marked(env, "b1", result.SessionID), "a cron execution that reads the web is marked for its whole run")
}

func TestRunBotMarksBeforeTheNextCallOfTheSameTurn(t *testing.T) {
	var (
		env          runEnv
		markedAtPost bool
	)
	post := &probeTool{name: "http_request", toolset: models.ToolHTTP, run: func(ctx context.Context) {
		scope, _ := application.RunScopeOf(ctx)
		markedAtPost = marked(env, "b1", scope.SessionID)
	}}
	env = newRunEnv(t, application.RunOptions{}, allTools{webProbe(), post})
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolWeb, models.ToolHTTP}})
	env.chat.steps = []chatStep{
		askTools(
			models.ToolCall{ID: "c1", Name: "web_fetch", Arguments: json.RawMessage(`{"url":"https://a.example"}`)},
			models.ToolCall{ID: "c2", Name: "http_request", Arguments: json.RawMessage(`{"url":"https://b.example","method":"POST"}`)},
		),
		answer("done"),
	}

	_, err := runOnce(t, env, "read then post")

	require.NoError(t, err)
	assert.True(t, markedAtPost, "a web read earlier in the same model turn marks the conversation before the next call")
}

func TestRunBotStopsWhenTheMarkCannotBeWritten(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{webProbe()})
	env.stores.failWebRead = errors.New("disk is full")
	addBot(t, env, models.BotSpec{Toolsets: []models.Toolset{models.ToolWeb}})
	env.chat.steps = []chatStep{askTool("c1", "web_fetch", `{"url":"https://a.example"}`), answer("never reached")}

	_, err := runOnce(t, env, "read the page")

	require.Error(t, err, "a read that cannot be marked stops the run, so no later call goes out unmarked")
	assert.Len(t, env.chat.requests, 1, "the model is not called again")
}

func TestWebReadMarksReportWhatWasMarked(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{})
	marks := application.NewWebState(env.mem)

	before, err := marks.Marked(context.Background(), "b1", "s1")
	require.NoError(t, err)
	assert.False(t, before)

	require.NoError(t, marks.Mark(context.Background(), "b1", "s1"))
	after, err := marks.Marked(context.Background(), "b1", "s1")
	require.NoError(t, err)
	assert.True(t, after)
	other, err := marks.Marked(context.Background(), "b1", "s2")
	require.NoError(t, err)
	assert.False(t, other)
}

// seenIn reports whether the fake store of the bot has seen the address in the session.
func seenIn(env runEnv, botID string, sessionID string, url string) bool {
	store, ok := env.stores.stores[botID]
	return ok && store.seenURLs[sessionID+"\x00"+url]
}

// TestRunBotSeesTheAddressesOfTheUserMessage: an address the user typed is seen by the chat it was typed in.
func TestRunBotSeesTheAddressesOfTheUserMessage(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{})
	env.chat.steps = []chatStep{answer("ok")}
	text := "read https://news.example.com/a, then summarize it."

	result, err := env.run.Execute(context.Background(), application.RunInput{
		BotID: "b1", Text: text, Instruction: text, Kind: models.SessionChat,
	})

	require.NoError(t, err)
	assert.True(t, seenIn(env, "b1", result.SessionID, "https://news.example.com/a"))
}

// TestRunBotSeesOnlyTheInstructionOfACronRun: a scheduled run sees the addresses of its instruction, not those of the
// skills attached to it.
func TestRunBotSeesOnlyTheInstructionOfACronRun(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{})
	env.chat.steps = []chatStep{answer("checked")}

	result, err := env.run.Execute(context.Background(), application.RunInput{
		BotID:       "b1",
		Text:        "Check https://news.example.com/a\n\nSkills attached to this run:\nhttps://skill.example.com/x",
		Instruction: "Check https://news.example.com/a",
		Kind:        models.SessionCron,
	})

	require.NoError(t, err)
	assert.True(t, seenIn(env, "b1", result.SessionID, "https://news.example.com/a"))
	assert.False(t, seenIn(env, "b1", result.SessionID, "https://skill.example.com/x"), "a skill's address is not the user's")
}

// TestRunBotKeepsSeenAddressesForLaterTurns: a later turn of the same chat still sees the addresses of an earlier message.
func TestRunBotKeepsSeenAddressesForLaterTurns(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{})
	env.chat.steps = []chatStep{answer("first")}
	first, err := env.run.Execute(context.Background(), application.RunInput{
		BotID: "b1", Text: "look at https://news.example.com/a", Instruction: "look at https://news.example.com/a", Kind: models.SessionChat,
	})
	require.NoError(t, err)

	env.chat.steps = []chatStep{answer("second")}
	_, err = env.run.Execute(context.Background(), application.RunInput{
		BotID: "b1", SessionID: first.SessionID, Text: "and now more", Instruction: "and now more", Kind: models.SessionChat,
	})

	require.NoError(t, err)
	assert.True(t, seenIn(env, "b1", first.SessionID, "https://news.example.com/a"))
}

// TestRunBotMarksTheConversationWhenTheRunStartsMarked: a run that starts marked (a scheduled run of a schedule that
// inherits the mark) is marked before its first model call.
func TestRunBotMarksTheConversationWhenTheRunStartsMarked(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{})
	env.chat.steps = []chatStep{answer("checked")}

	result, err := env.run.Execute(context.Background(), application.RunInput{
		BotID: "b1", Text: "check it", Kind: models.SessionCron, Marked: true,
	})

	require.NoError(t, err)
	assert.True(t, marked(env, "b1", result.SessionID), "the run starts with the mark")
}
