package bots_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
)

// The conversations list reads the chat sessions of a bot from its file: only chats, the one written to last first, each with
// the text of its first message. A scheduled run never shows up in it.
func TestListSessionsReturnsChatsOnlyNewestWrittenFirstWithTheirFirstUserText(t *testing.T) {
	env := newMemoryEnv(t)
	ctx := context.Background()
	store, err := env.stores.Open(ctx, "a1")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, store.Close()) })

	create := func(id string, kind models.SessionKind) {
		t.Helper()
		session, err := models.NewSession(id, kind, integrationNow)
		require.NoError(t, err)
		require.NoError(t, store.CreateSession(ctx, session))
	}
	appendTurn := func(sessionID string, kind models.SessionKind, role models.Role, content string) {
		t.Helper()
		message, err := models.NewMessage(sessionID, kind, role, content, integrationNow)
		require.NoError(t, err)
		require.NoError(t, store.AppendMessage(ctx, message))
	}
	create("chat-a", models.SessionChat)
	create("chat-b", models.SessionChat)
	create("cron-1", models.SessionCron)
	appendTurn("chat-a", models.SessionChat, models.RoleUser, "primera")
	appendTurn("chat-b", models.SessionChat, models.RoleUser, "segunda")
	appendTurn("cron-1", models.SessionCron, models.RoleUser, "programada")
	appendTurn("chat-a", models.SessionChat, models.RoleAssistant, "respuesta")

	sessions, err := store.ListSessions(ctx, models.SessionChat, 10)

	require.NoError(t, err)
	require.Len(t, sessions, 2)
	assert.Equal(t, "chat-a", sessions[0].Session().ID(), "chat-a was written to last")
	assert.Equal(t, "primera", sessions[0].FirstUser())
	assert.Equal(t, models.SessionChat, sessions[0].Session().Kind())
	assert.Equal(t, "chat-b", sessions[1].Session().ID())
	assert.Equal(t, "segunda", sessions[1].FirstUser())

	limited, err := store.ListSessions(ctx, models.SessionChat, 1)
	require.NoError(t, err)
	require.Len(t, limited, 1)
	assert.Equal(t, "chat-a", limited[0].Session().ID())
}
