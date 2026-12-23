package application_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSendPassesTheUsersWordsAsTheInstruction: a message the user sends is the instruction of its turn, so the addresses in
// it are seen by the conversation.
func TestSendPassesTheUsersWordsAsTheInstruction(t *testing.T) {
	env := newChatEnv(t)
	addChatBot(t, env, false)
	startChat(t, env)
	text := "read https://news.example.com/a and tell me"

	sessionID, err := env.turns.Send(context.Background(), "b1", "", text)

	require.NoError(t, err)
	waitIdle(t, env, sessionID)
	inputs := env.runner.Inputs()
	require.Len(t, inputs, 1)
	assert.Equal(t, text, inputs[0].Instruction)
}
