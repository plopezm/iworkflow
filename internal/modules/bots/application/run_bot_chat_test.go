package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// A chat records the user's message before it starts the turn, so the screen shows it at once. The run must then build the
// prompt from the session alone: the message is in the history once, and it is not recorded a second time.
func TestRunBotWithAUserMessageAlreadyRecordedUsesItOnce(t *testing.T) {
	env := newRunEnv(t, application.RunOptions{}, allTools{})
	addBot(t, env, models.BotSpec{SystemPrompt: "Eres útil."})
	ctx := context.Background()
	recorded, err := application.NewRecordMessage(env.mem).Execute(ctx, "b1", application.MessageInput{
		Kind: models.SessionChat, Role: models.RoleUser, Content: "hola",
	})
	require.NoError(t, err)
	env.chat.steps = []chatStep{answer("¡hola!")}

	result, err := env.run.Execute(ctx, application.RunInput{
		BotID: "b1", SessionID: recorded.SessionID(), Text: "hola", Kind: models.SessionChat, UserRecorded: true,
	})

	require.NoError(t, err)
	assert.Equal(t, recorded.SessionID(), result.SessionID)
	require.Len(t, env.chat.requests, 1)
	users := 0
	for _, message := range env.chat.requests[0].Messages {
		if message.Role == models.RoleUser {
			users++
		}
	}
	assert.Equal(t, 1, users, "the user's message reaches the model once")
	store, err := env.stores.Open(ctx, "b1")
	require.NoError(t, err)
	stored, err := store.ListMessages(ctx, recorded.SessionID(), 10)
	require.NoError(t, err)
	assert.Len(t, stored, 2, "the message and the answer, and nothing else")
}
