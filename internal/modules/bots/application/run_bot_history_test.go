package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// turn is one message of a chat request, as role and content.
type turn struct {
	role    models.Role
	content string
}

// sentTurns lists the messages of a request in the order the model reads them.
func sentTurns(request models.ChatRequest) []turn {
	out := make([]turn, 0, len(request.Messages))
	for _, message := range request.Messages {
		out = append(out, turn{role: message.Role, content: message.Content})
	}
	return out
}

// recordTurn stores a message of bot b1 in a session, as an earlier run would have.
func recordTurn(t *testing.T, env runEnv, sessionID string, role models.Role, content string) {
	t.Helper()
	_, err := application.NewRecordMessage(env.mem).Execute(context.Background(), "b1", application.MessageInput{
		SessionID: sessionID, Kind: models.SessionChat, Role: role, Content: content,
	})
	require.NoError(t, err)
}

// runInSession runs one turn of bot b1 in the given session.
func runInSession(t *testing.T, env runEnv, sessionID string, text string) (application.RunResult, error) {
	t.Helper()
	return env.run.Execute(context.Background(), application.RunInput{BotID: "b1", SessionID: sessionID, Text: text, Kind: models.SessionChat})
}

func TestRunBotReplaysEarlierUserAndAssistantTurnsInOrder(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful."})
	recordTurn(t, env, "s1", models.RoleUser, "first question")
	recordTurn(t, env, "s1", models.RoleTool, `<tool_output name="notify" status="ok">sent</tool_output>`)
	recordTurn(t, env, "s1", models.RoleAssistant, "first answer")
	env.chat.steps = []chatStep{answer("second answer")}

	res, err := runInSession(t, env, "s1", "second question")

	require.NoError(t, err)
	assert.Equal(t, "s1", res.SessionID, "the run keeps the session it was given")
	assert.Equal(t, []turn{
		{models.RoleSystem, "You are helpful."},
		{models.RoleUser, "first question"},
		{models.RoleAssistant, "first answer"},
		{models.RoleUser, "second question"},
	}, sentTurns(env.chat.requests[0]), "tool rows are not replayed; the new message comes last")
}

func TestRunBotReplaysOnlyTheLastHistoryMessages(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{HistoryMessages: 3}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful."})
	recordTurn(t, env, "s1", models.RoleUser, "u1")
	recordTurn(t, env, "s1", models.RoleAssistant, "a1")
	recordTurn(t, env, "s1", models.RoleUser, "u2")
	recordTurn(t, env, "s1", models.RoleAssistant, "a2")
	recordTurn(t, env, "s1", models.RoleUser, "u3")
	env.chat.steps = []chatStep{answer("ok")}

	_, err := runInSession(t, env, "s1", "now")

	require.NoError(t, err)
	assert.Equal(t, []turn{
		{models.RoleSystem, "You are helpful."},
		{models.RoleUser, "u2"},
		{models.RoleAssistant, "a2"},
		{models.RoleUser, "u3"},
		{models.RoleUser, "now"},
	}, sentTurns(env.chat.requests[0]), "only the last HistoryMessages messages of the session are replayed")
}

func TestRunBotNeverReplaysAnotherSession(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful."})
	recordTurn(t, env, "other", models.RoleUser, "someone else's question")
	recordTurn(t, env, "other", models.RoleAssistant, "someone else's answer")
	env.chat.steps = []chatStep{answer("ok")}

	_, err := runInSession(t, env, "s1", "hello")

	require.NoError(t, err)
	assert.Equal(t, []turn{
		{models.RoleSystem, "You are helpful."},
		{models.RoleUser, "hello"},
	}, sentTurns(env.chat.requests[0]))
}

func TestRunBotFirstTurnSendsOnlyTheSystemPromptAndTheMessage(t *testing.T) {
	want := []turn{
		{models.RoleSystem, "You are helpful."},
		{models.RoleUser, "hello"},
	}
	t.Run("no session given", func(t *testing.T) {
		env := newRunEnv(t, application.RunOptions{}, allTools{})
		addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful."})
		env.chat.steps = []chatStep{answer("hi")}

		res, err := runOnce(t, env, "hello")

		require.NoError(t, err)
		assert.Equal(t, "hi", res.Text)
		assert.Equal(t, want, sentTurns(env.chat.requests[0]))
	})
	t.Run("new session given", func(t *testing.T) {
		env := newRunEnv(t, application.RunOptions{}, allTools{})
		addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful."})
		env.chat.steps = []chatStep{answer("hi")}

		_, err := runInSession(t, env, "fresh", "hello")

		require.NoError(t, err)
		assert.Equal(t, want, sentTurns(env.chat.requests[0]), "a session with no messages adds nothing")
	})
}

func TestRunBotDoesNotRepeatTheNewMessageOnLaterTurns(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "You are helpful."})
	env.chat.steps = []chatStep{answer("one"), answer("two")}

	_, err := runInSession(t, env, "s1", "turn one")
	require.NoError(t, err)
	_, err = runInSession(t, env, "s1", "turn two")
	require.NoError(t, err)

	assert.Equal(t, []turn{
		{models.RoleSystem, "You are helpful."},
		{models.RoleUser, "turn one"},
		{models.RoleAssistant, "one"},
		{models.RoleUser, "turn two"},
	}, sentTurns(env.chat.requests[1]), "each stored turn is replayed once, and the new message is not stored before it is read")
}
