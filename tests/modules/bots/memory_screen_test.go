package bots_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/presentation/state"
)

// memoryOf returns the stored memories of bot b1 through the use case, so the assertions read what the screen wrote.
func memoryOf(t *testing.T, env screenEnv) []models.Memory {
	t.Helper()
	memories, err := application.NewListMemories(env.memory).Execute(context.Background(), "b1")
	require.NoError(t, err)
	return memories
}

// historyOf returns the change history of bot b1, newest first.
func historyOf(t *testing.T, env screenEnv) []models.Change {
	t.Helper()
	changes, err := application.NewListChanges(env.memory).Execute(context.Background(), "b1", 0)
	require.NoError(t, err)
	return changes
}

func TestMemoryScreenListsTheMemoriesOfTheBot(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	_, err := application.NewSaveMemory(env.memory).Execute(context.Background(), "b1", "The user likes green tea.")
	require.NoError(t, err)

	rec := env.do(t, http.MethodGet, state.BotMemoryScreenURL("b1"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "The user likes green tea.")
	assert.Contains(t, rec.Body.String(), state.BotMemoryEditorURL("b1", memoryOf(t, env)[0].ID()), "each memory can be edited")
}

func TestSaveMemoryStoresItAndRecordsTheUserChange(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodPost, state.BotMemorySaveURL("b1"), url.Values{"content": {"The user lives in Madrid."}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Memory saved.")

	memories := memoryOf(t, env)
	require.Len(t, memories, 1)
	assert.Equal(t, "The user lives in Madrid.", memories[0].Content())

	history := historyOf(t, env)
	require.Len(t, history, 1, "a memory the user saves is recorded in the history")
	assert.Equal(t, models.EntityMemory, history[0].Entity())
	assert.Equal(t, models.ActionCreate, history[0].Action())
	assert.Equal(t, models.ActorUser, history[0].Actor())
}

func TestSaveMemoryRefusesAnInvalidMemoryAndKeepsWhatWasTyped(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	tooLong := strings.Repeat("x", 20001)

	rec := env.do(t, http.MethodPost, state.BotMemorySaveURL("b1"), url.Values{"content": {tooLong}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "invalid memory")
	assert.Contains(t, rec.Body.String(), strings.Repeat("x", 100), "the typed text stays in the editor")
	assert.Empty(t, memoryOf(t, env), "an invalid memory is not stored")
	assert.Empty(t, historyOf(t, env), "and it is not recorded")
}

func TestEditMemoryShowsItAndUpdatesIt(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	saved, err := application.NewSaveMemory(env.memory).Execute(context.Background(), "b1", "Old fact.")
	require.NoError(t, err)

	editor := env.do(t, http.MethodGet, state.BotMemoryEditorURL("b1", saved.Memory.ID()), nil)
	require.Equal(t, http.StatusOK, editor.Code)
	assert.Contains(t, editor.Body.String(), "Old fact.")

	rec := env.do(t, http.MethodPost, state.BotMemorySaveURL("b1"), url.Values{"memory_id": {saved.Memory.ID()}, "content": {"New fact."}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Memory saved.")
	memories := memoryOf(t, env)
	require.Len(t, memories, 1)
	assert.Equal(t, "New fact.", memories[0].Content())

	history := historyOf(t, env)
	require.Len(t, history, 2)
	assert.Equal(t, models.ActionUpdate, history[0].Action())
	assert.Equal(t, models.ActorUser, history[0].Actor())
}

func TestDeleteMemoryRemovesItAndRecordsTheChange(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	saved, err := application.NewSaveMemory(env.memory).Execute(context.Background(), "b1", "Forget me.")
	require.NoError(t, err)

	rec := env.do(t, http.MethodPost, state.BotMemoryDeleteURL("b1", saved.Memory.ID()), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Memory deleted.")
	assert.Empty(t, memoryOf(t, env))

	history := historyOf(t, env)
	require.Len(t, history, 2)
	assert.Equal(t, models.ActionDelete, history[0].Action())
}

func TestMemorySavedWithoutVectorSaysSo(t *testing.T) {
	env := newScreenEnv(t, failingEmbedders{})
	env.addProvider(t, "p1", "Local")
	bot, err := models.NewBot("b1", models.BotSpec{
		Name: "Alpha", Chat: models.ModelRef{ProviderID: "p1", Model: "llama3"},
		Embedding: models.ModelRef{ProviderID: "p1", Model: "emb"}, Workdir: "/srv/alpha",
	})
	require.NoError(t, err)
	require.NoError(t, env.repo.SaveBot(context.Background(), bot))

	rec := env.do(t, http.MethodPost, state.BotMemorySaveURL("b1"), url.Values{"content": {"Kept by keywords."}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Memory saved without a vector")
	assert.Contains(t, rec.Body.String(), "embeddings endpoint down", "the reason is shown")
	assert.Len(t, memoryOf(t, env), 1, "the memory itself is stored")
}

func TestEditingAMissingMemorySaysSo(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)

	rec := env.do(t, http.MethodGet, state.BotMemoryEditorURL("b1", "no-such-memory"), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), berrors.ErrMemoryNotFound.Error(), "the refusal is shown in the screen")
	assert.NotContains(t, rec.Body.String(), `data-memory-editor`, "no editor opens for a memory that does not exist")
}

func TestCrossSiteWriteNeverReachesTheMemoryScreens(t *testing.T) {
	env := newScreenEnv(t, nil)
	env.addProvider(t, "p1", "Local")
	env.addBot(t, "b1", "Alpha", "/srv/alpha", false)
	rec := env.do(t, http.MethodPost, state.BotMemorySaveURL("b1"), url.Values{"content": {"Evil."}}, "Origin", "https://evil.example")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Empty(t, memoryOf(t, env))
}
