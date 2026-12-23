package bots_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// TestWebReadMarkIsPerSessionAndSurvivesARestart: a session that read web content stays marked, for every later turn and
// after the bot's file is closed and opened again (a restart). Other sessions of the bot are not marked.
func TestWebReadMarkIsPerSessionAndSurvivesARestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	stores, err := persistence.NewMemoryStores(dir)
	require.NoError(t, err)
	store, err := stores.Open(ctx, "a1")
	require.NoError(t, err)
	for _, id := range []string{"chat1", "chat2"} {
		session, err := models.NewSession(id, models.SessionChat, integrationNow)
		require.NoError(t, err)
		require.NoError(t, store.CreateSession(ctx, session))
	}

	marked, err := store.WebRead(ctx, "chat1")
	require.NoError(t, err)
	assert.False(t, marked, "a new session has read no web content")

	require.NoError(t, store.MarkWebRead(ctx, "chat1"))
	require.NoError(t, store.MarkWebRead(ctx, "chat1"), "marking twice is not an error")
	marked, err = store.WebRead(ctx, "chat1")
	require.NoError(t, err)
	assert.True(t, marked)
	other, err := store.WebRead(ctx, "chat2")
	require.NoError(t, err)
	assert.False(t, other, "the mark is per session")
	require.NoError(t, store.Close())

	// A restart: a new store over the same folder reads the mark back from the bot's file.
	restarted, err := persistence.NewMemoryStores(dir)
	require.NoError(t, err)
	reopened, err := restarted.Open(ctx, "a1")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, reopened.Close()) })
	marked, err = reopened.WebRead(ctx, "chat1")
	require.NoError(t, err)
	assert.True(t, marked, "the mark survives a restart")
}

// TestSeenURLsArePerSessionAndSurviveARestart: an address the conversation has seen (in a search result or in a user
// message) stays seen for its later turns and after a restart. Other sessions and other addresses are not seen.
func TestSeenURLsArePerSessionAndSurviveARestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	stores, err := persistence.NewMemoryStores(dir)
	require.NoError(t, err)
	store, err := stores.Open(ctx, "a1")
	require.NoError(t, err)
	session, err := models.NewSession("chat1", models.SessionChat, integrationNow)
	require.NoError(t, err)
	require.NoError(t, store.CreateSession(ctx, session))

	seen, err := store.SeenURL(ctx, "chat1", "https://a.example/news")
	require.NoError(t, err)
	assert.False(t, seen, "an address nobody gave the bot is not seen")

	require.NoError(t, store.RecordSeenURLs(ctx, "chat1", []string{"https://a.example/news", "https://b.example/x"}))
	require.NoError(t, store.RecordSeenURLs(ctx, "chat1", []string{"https://a.example/news"}), "recording twice is not an error")
	seen, err = store.SeenURL(ctx, "chat1", "https://a.example/news")
	require.NoError(t, err)
	assert.True(t, seen)
	other, err := store.SeenURL(ctx, "chat1", "https://a.example/news?q=1")
	require.NoError(t, err)
	assert.False(t, other, "a URL that only extends a seen one is not seen")
	otherSession, err := store.SeenURL(ctx, "chat2", "https://a.example/news")
	require.NoError(t, err)
	assert.False(t, otherSession, "the seen set is per session")
	require.NoError(t, store.Close())

	restarted, err := persistence.NewMemoryStores(dir)
	require.NoError(t, err)
	reopened, err := restarted.Open(ctx, "a1")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, reopened.Close()) })
	seen, err = reopened.SeenURL(ctx, "chat1", "https://b.example/x")
	require.NoError(t, err)
	assert.True(t, seen, "the seen set survives a restart")
}
