package application_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// actionTool is a tool whose behaviour the test writes: it runs when the scripted model asks for it.
type actionTool struct {
	name    string
	toolset models.Toolset
	run     func(ctx context.Context) (string, error)
}

func (t *actionTool) Name() string            { return t.name }
func (t *actionTool) Description() string     { return "action " + t.name }
func (t *actionTool) Toolset() models.Toolset { return t.toolset }
func (t *actionTool) Schema() json.RawMessage { return json.RawMessage(`{"type":"object"}`) }

func (t *actionTool) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	return t.run(ctx)
}

// systemPromptOf returns the system message of a request the bot sent to the model.
func systemPromptOf(t *testing.T, request models.ChatRequest) string {
	t.Helper()
	require.NotEmpty(t, request.Messages)
	require.Equal(t, models.RoleSystem, request.Messages[0].Role)
	return request.Messages[0].Content
}

const reminderTag = "<reminder>"

func TestRunBotRemindsToPersistEveryNudgeEveryTurnsWithoutAChange(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{NudgeEvery: 2}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: []models.Toolset{models.ToolMemory}})
	env.chat.steps = []chatStep{answer("one"), answer("two"), answer("three")}

	for _, text := range []string{"a", "b", "c"} {
		_, err := runOnce(t, env, text)
		require.NoError(t, err)
	}

	require.Len(t, env.chat.requests, 3)
	assert.NotContains(t, systemPromptOf(t, env.chat.requests[0]), reminderTag)
	reminded := systemPromptOf(t, env.chat.requests[1])
	assert.Contains(t, reminded, reminderTag, "the second turn without a change is reminded")
	assert.Contains(t, reminded, "memory", "the reminder names the memory tool")
	assert.NotContains(t, reminded, "skill_manage", "a bot without skill_manage is not sent to it")
	assert.NotContains(t, systemPromptOf(t, env.chat.requests[2]), reminderTag, "the counter restarts with the reminder")
}

func TestRunBotRestartsTheCountWhenTheBotChangesSomething(t *testing.T) {
	var env runEnv
	save := &actionTool{name: "remember", toolset: models.ToolMemory, run: func(ctx context.Context) (string, error) {
		_, err := application.NewSaveMemory(env.mem.By(models.ActorBot)).Execute(ctx, "b1", "a fact of the conversation")
		return "saved", err
	}}
	env = newRunEnv(t, application.RunOptions{NudgeEvery: 2}, allTools{save})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: []models.Toolset{models.ToolMemory}})
	env.chat.steps = []chatStep{
		askTool("t1", "remember", "{}"), answer("saved"), // turn 1 saves: the count restarts
		answer("two"),   // turn 2: one turn since the change
		answer("three"), // turn 3: two turns since the change, so the reminder comes
	}

	for _, text := range []string{"a", "b", "c"} {
		_, err := runOnce(t, env, text)
		require.NoError(t, err)
	}

	require.Len(t, env.chat.requests, 4)
	assert.NotContains(t, systemPromptOf(t, env.chat.requests[0]), reminderTag)
	assert.NotContains(t, systemPromptOf(t, env.chat.requests[2]), reminderTag, "one turn after the change is not yet a reminder")
	assert.Contains(t, systemPromptOf(t, env.chat.requests[3]), reminderTag, "two turns after the change is")
}

func TestRunBotNeverRemindsABotWithoutMemoryOrSkillTools(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{NudgeEvery: 1}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: []models.Toolset{models.ToolNotify}})
	env.chat.steps = []chatStep{answer("one"), answer("two")}

	for _, text := range []string{"a", "b"} {
		_, err := runOnce(t, env, text)
		require.NoError(t, err)
	}
	for _, request := range env.chat.requests {
		assert.NotContains(t, systemPromptOf(t, request), reminderTag)
	}
}

func TestRunBotRemindsEveryTenTurnsByDefault(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful.", Toolsets: []models.Toolset{models.ToolSkillManage}})
	for i := 0; i < 10; i++ {
		env.chat.steps = append(env.chat.steps, answer("ok"))
	}

	for i := 0; i < 10; i++ {
		_, err := runOnce(t, env, "turn")
		require.NoError(t, err)
	}

	require.Len(t, env.chat.requests, 10)
	for i := 0; i < 9; i++ {
		assert.NotContains(t, systemPromptOf(t, env.chat.requests[i]), reminderTag, "turn %d", i+1)
	}
	reminded := systemPromptOf(t, env.chat.requests[9])
	assert.Contains(t, reminded, reminderTag, "the tenth turn without a change is reminded")
	assert.Contains(t, reminded, "skill_manage")
	assert.NotContains(t, reminded, "memory", "a bot without the memory tool is not sent to it")
}

// Compile-time check that the test tool is a registry tool.
var _ outbound.Tool = (*actionTool)(nil)
