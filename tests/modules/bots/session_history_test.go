package bots_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
)

func TestListMessagesReturnsTheLastMessagesOldestFirstOfOneSession(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	store, err := env.stores.Open(ctx, "a1")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, store.Close()) })

	for _, id := range []string{"s1", "s2"} {
		session, err := models.NewSession(id, models.SessionChat, integrationNow)
		require.NoError(t, err)
		require.NoError(t, store.CreateSession(ctx, session))
	}
	appendTurn := func(sessionID string, role models.Role, content string) {
		t.Helper()
		message, err := models.NewMessage(sessionID, models.SessionChat, role, content, integrationNow)
		require.NoError(t, err)
		require.NoError(t, store.AppendMessage(ctx, message))
	}
	appendTurn("s1", models.RoleUser, "one")
	appendTurn("s1", models.RoleAssistant, "two")
	appendTurn("s1", models.RoleTool, "three")
	appendTurn("s1", models.RoleUser, "four")
	appendTurn("s2", models.RoleUser, "alien")

	contents := func(messages []models.Message) []string {
		out := make([]string, 0, len(messages))
		for _, message := range messages {
			out = append(out, message.Content())
		}
		return out
	}

	last3, err := store.ListMessages(ctx, "s1", 3)
	require.NoError(t, err)
	require.Len(t, last3, 3)
	assert.Equal(t, []string{"two", "three", "four"}, contents(last3), "the last 3, oldest first")
	assert.Equal(t, models.RoleAssistant, last3[0].Role(), "roles survive the round trip")
	assert.Equal(t, "s1", last3[0].SessionID())
	assert.Equal(t, models.SessionChat, last3[0].Kind())
	assert.True(t, last3[0].CreatedAt().Equal(integrationNow), "the timestamp survives the round trip")

	all, err := store.ListMessages(ctx, "s1", 20)
	require.NoError(t, err)
	assert.Equal(t, []string{"one", "two", "three", "four"}, contents(all), "a limit above the count returns every message")

	other, err := store.ListMessages(ctx, "s2", 20)
	require.NoError(t, err)
	assert.Equal(t, []string{"alien"}, contents(other), "another session's messages never leak")

	unknown, err := store.ListMessages(ctx, "nope", 20)
	require.NoError(t, err)
	assert.Empty(t, unknown, "an unknown session has no messages")

	none, err := store.ListMessages(ctx, "s1", 0)
	require.NoError(t, err)
	assert.Empty(t, none, "a zero limit returns nothing")
}
