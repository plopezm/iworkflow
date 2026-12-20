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
)

var memNow = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

var embeddingModel = models.ModelRef{ProviderID: "p", Model: "emb-1"}

type memFixture struct {
	deps      application.MemoryDeps
	repo      *fakeRepo
	stores    *fakeMemoryStores
	embedders *fakeEmbedders
	embedder  *fakeEmbedder
	clock     *fixedClock
}

// newMemFixture seeds two bots: "lex" without embeddings and "vec" with an embeddings model.
func newMemFixture(t *testing.T, maxChars int) memFixture {
	t.Helper()
	repo := newFakeRepo()
	lex, err := models.NewBot("lex", models.BotSpec{Name: "Lex", Chat: models.ModelRef{ProviderID: "p", Model: "chat"}, Workdir: "/work/lex"})
	require.NoError(t, err)
	vec, err := models.NewBot("vec", models.BotSpec{
		Name: "Vec", Chat: models.ModelRef{ProviderID: "p", Model: "chat"}, Embedding: embeddingModel, Workdir: "/work/vec",
	})
	require.NoError(t, err)
	repo.bots[lex.ID()] = lex
	repo.bots[vec.ID()] = vec

	embedder := &fakeEmbedder{}
	clock := &fixedClock{at: memNow}
	f := memFixture{
		repo: repo, stores: newFakeMemoryStores(), embedders: &fakeEmbedders{embedder: embedder}, embedder: embedder, clock: clock,
	}
	f.deps = application.MemoryDeps{
		Bots: repo, Stores: f.stores, Embedders: f.embedders, Clock: clock, IDs: &sequenceIDs{},
		Chunking: models.ChunkOptions{MaxChars: maxChars, Overlap: 0},
	}
	return f
}

func TestSaveMemoryChunksEmbedsEachChunkAndStores(t *testing.T) {
	f := newMemFixture(t, 12)
	ctx := context.Background()

	write, err := application.NewSaveMemory(f.deps).Execute(ctx, "vec", "alpha one\n\nbeta two\n\ngamma three")
	require.NoError(t, err)
	assert.NoError(t, write.EmbedError)
	assert.True(t, write.Embedded)
	assert.Equal(t, 3, write.Chunks)
	assert.Equal(t, "alpha one\n\nbeta two\n\ngamma three", write.Memory.Content())
	assert.Equal(t, []models.ModelRef{embeddingModel}, f.embedders.asked)

	store := f.stores.stores["vec"]
	require.NotNil(t, store)
	chunks := store.chunks[write.Memory.ID()]
	require.Len(t, chunks, 3)
	for _, chunk := range chunks {
		assert.Len(t, chunk.Embedding, 3, "every chunk carries its vector")
		assert.Equal(t, embeddingModel.Key(), chunk.Model, "the vector remembers the model that produced it")
	}
}

func TestSaveMemoryWithoutEmbeddingModelStoresLexicalOnly(t *testing.T) {
	f := newMemFixture(t, 40)

	write, err := application.NewSaveMemory(f.deps).Execute(context.Background(), "lex", "alpha note")
	require.NoError(t, err)
	assert.False(t, write.Embedded)
	assert.NoError(t, write.EmbedError)
	assert.Empty(t, f.embedders.asked, "a bot without embeddings never asks for a vector")
	assert.Equal(t, 0, f.embedder.calls)
	for _, chunk := range f.stores.stores["lex"].chunks[write.Memory.ID()] {
		assert.Nil(t, chunk.Embedding)
	}
}

func TestSaveMemoryKeepsTheSaveWhenTheEmbedderFails(t *testing.T) {
	f := newMemFixture(t, 40)
	f.embedder.fail = errors.New("timeout")

	write, err := application.NewSaveMemory(f.deps).Execute(context.Background(), "vec", "alpha note")
	require.NoError(t, err, "a failing embedder does not lose the memory")
	assert.False(t, write.Embedded)
	assert.ErrorIs(t, write.EmbedError, berrors.ErrEmbedding)
	stored, ok := f.stores.stores["vec"].memories[write.Memory.ID()]
	require.True(t, ok, "the memory is stored as lexical-only")
	assert.Equal(t, "alpha note", stored.Content())
	for _, chunk := range f.stores.stores["vec"].chunks[write.Memory.ID()] {
		assert.Nil(t, chunk.Embedding)
	}
}

func TestSaveMemoryRejectsUnknownBotBeforeOpeningAFile(t *testing.T) {
	f := newMemFixture(t, 40)

	_, err := application.NewSaveMemory(f.deps).Execute(context.Background(), "../etc", "alpha")
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)
	assert.Empty(t, f.stores.opened, "no store is opened for a bot that does not exist")
}

func TestSaveMemoryRejectsEmptyContentBeforeOpeningAFile(t *testing.T) {
	f := newMemFixture(t, 40)

	_, err := application.NewSaveMemory(f.deps).Execute(context.Background(), "vec", "   ")
	assert.ErrorIs(t, err, berrors.ErrInvalidMemory)
	assert.Empty(t, f.stores.opened)
}

func TestSaveMemoryReportsStorageFailures(t *testing.T) {
	f := newMemFixture(t, 40)
	f.stores.failOpen = errDisk

	_, err := application.NewSaveMemory(f.deps).Execute(context.Background(), "vec", "alpha")
	assert.ErrorIs(t, err, berrors.ErrMemoryStorage)
	assert.ErrorIs(t, err, errDisk)
}

func TestUpdateMemoryReplacesContentAndKeepsCreationTime(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	saved, err := application.NewSaveMemory(f.deps).Execute(ctx, "vec", "alpha note")
	require.NoError(t, err)

	f.clock.at = memNow.Add(time.Hour)
	update, err := application.NewUpdateMemory(f.deps).Execute(ctx, "vec", saved.Memory.ID(), "beta gamma")
	require.NoError(t, err)
	assert.Equal(t, "beta gamma", update.Memory.Content())
	assert.Equal(t, memNow, update.Memory.CreatedAt(), "creation time is kept")
	assert.Equal(t, memNow.Add(time.Hour), update.Memory.UpdatedAt())
	assert.True(t, update.Embedded)

	chunks := f.stores.stores["vec"].chunks[saved.Memory.ID()]
	require.Len(t, chunks, 1)
	assert.Equal(t, "beta gamma", chunks[0].Text, "old chunks are replaced")
}

func TestUpdateMemoryRejectsUnknownMemoryAndEmptyContent(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	saved, err := application.NewSaveMemory(f.deps).Execute(ctx, "vec", "alpha note")
	require.NoError(t, err)

	_, err = application.NewUpdateMemory(f.deps).Execute(ctx, "vec", "nope", "beta")
	assert.ErrorIs(t, err, berrors.ErrMemoryNotFound)

	_, err = application.NewUpdateMemory(f.deps).Execute(ctx, "vec", saved.Memory.ID(), " ")
	assert.ErrorIs(t, err, berrors.ErrInvalidMemory)
	assert.Equal(t, "alpha note", f.stores.stores["vec"].memories[saved.Memory.ID()].Content(), "rejected input changes nothing")
}

func TestDeleteMemoryRemovesItAndItsChunks(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	saved, err := application.NewSaveMemory(f.deps).Execute(ctx, "vec", "alpha note")
	require.NoError(t, err)

	require.NoError(t, application.NewDeleteMemory(f.deps).Execute(ctx, "vec", saved.Memory.ID()))
	assert.Empty(t, f.stores.stores["vec"].memories)
	assert.Empty(t, f.stores.stores["vec"].chunks)
	assert.ErrorIs(t, application.NewDeleteMemory(f.deps).Execute(ctx, "vec", saved.Memory.ID()), berrors.ErrMemoryNotFound)
}

func TestListMemoriesReturnsOnlyTheBotsOwn(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	_, err := application.NewSaveMemory(f.deps).Execute(ctx, "vec", "alpha note")
	require.NoError(t, err)
	_, err = application.NewSaveMemory(f.deps).Execute(ctx, "lex", "beta note")
	require.NoError(t, err)

	list, err := application.NewListMemories(f.deps).Execute(ctx, "vec")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "alpha note", list[0].Content())
}

func TestSearchMemoryMergesSemanticAndLexicalRanks(t *testing.T) {
	f := newMemFixture(t, 200)
	ctx := context.Background()
	save := application.NewSaveMemory(f.deps)
	for _, content := range []string{"beta beta beta", "alpha note about invoices", "gamma alpha"} {
		_, err := save.Execute(ctx, "vec", content)
		require.NoError(t, err)
	}

	search, err := application.NewSearchMemory(f.deps).Execute(ctx, "vec", "alpha", 5)
	require.NoError(t, err)
	assert.Equal(t, application.SearchHybrid, search.Mode)
	require.Len(t, search.Hits, 2, "the memory with no match in either ranking is left out")
	assert.Equal(t, "alpha note about invoices", search.Hits[0].Text, "the chunk ranked first by both lists wins")

	onlyWord, err := application.NewSearchMemory(f.deps).Execute(ctx, "vec", "invoices", 5)
	require.NoError(t, err)
	require.Len(t, onlyWord.Hits, 1, "a lexical match is kept even when the vectors do not match")
	assert.Equal(t, "alpha note about invoices", onlyWord.Hits[0].Text)
}

func TestSearchMemoryFallsBackToLexicalWhenTheEmbedderFails(t *testing.T) {
	f := newMemFixture(t, 200)
	ctx := context.Background()
	_, err := application.NewSaveMemory(f.deps).Execute(ctx, "vec", "alpha note about invoices")
	require.NoError(t, err)
	f.embedder.fail = errDisk

	search, err := application.NewSearchMemory(f.deps).Execute(ctx, "vec", "alpha", 5)
	require.NoError(t, err, "the search still answers")
	assert.Equal(t, application.SearchLexical, search.Mode)
	assert.ErrorIs(t, search.EmbedError, berrors.ErrEmbedding)
	require.Len(t, search.Hits, 1)
}

func TestSearchMemoryOfBotWithoutEmbeddingsIsLexical(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	_, err := application.NewSaveMemory(f.deps).Execute(ctx, "lex", "alpha note")
	require.NoError(t, err)

	search, err := application.NewSearchMemory(f.deps).Execute(ctx, "lex", "alpha", 3)
	require.NoError(t, err)
	assert.Equal(t, application.SearchLexical, search.Mode)
	assert.Empty(t, f.embedders.asked)
	require.Len(t, search.Hits, 1)
}

func TestSearchMemoryRejectsEmptyQuery(t *testing.T) {
	f := newMemFixture(t, 40)
	_, err := application.NewSearchMemory(f.deps).Execute(context.Background(), "vec", "  ", 5)
	assert.ErrorIs(t, err, berrors.ErrInvalidMemory)
}

func TestRecordMessageCreatesTheSessionWhenNeeded(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	record := application.NewRecordMessage(f.deps)

	first, err := record.Execute(ctx, "vec", application.MessageInput{Kind: models.SessionChat, Role: models.RoleUser, Content: "hola"})
	require.NoError(t, err)
	require.NotEmpty(t, first.SessionID())
	session, ok := f.stores.stores["vec"].sessions[first.SessionID()]
	require.True(t, ok)
	assert.Equal(t, models.SessionChat, session.Kind())

	second, err := record.Execute(ctx, "vec", application.MessageInput{
		SessionID: first.SessionID(), Kind: models.SessionChat, Role: models.RoleAssistant, Content: "buenas",
	})
	require.NoError(t, err)
	assert.Equal(t, first.SessionID(), second.SessionID())
	assert.Len(t, f.stores.stores["vec"].sessions, 1, "the existing session is reused")
	assert.Len(t, f.stores.stores["vec"].messages, 2)
}

func TestRecordMessageCreatesAGivenSessionIDAndKeepsItsKind(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	record := application.NewRecordMessage(f.deps)

	_, err := record.Execute(ctx, "vec", application.MessageInput{
		SessionID: "run-1", Kind: models.SessionCron, Role: models.RoleSystem, Content: "tarea diaria",
	})
	require.NoError(t, err)
	assert.Equal(t, models.SessionCron, f.stores.stores["vec"].sessions["run-1"].Kind())

	_, err = record.Execute(ctx, "vec", application.MessageInput{
		SessionID: "run-1", Kind: models.SessionChat, Role: models.RoleUser, Content: "hola",
	})
	assert.ErrorIs(t, err, berrors.ErrInvalidSession, "a cron session cannot take chat messages")
	assert.Len(t, f.stores.stores["vec"].messages, 1)
}

func TestRecordMessageRejectsUnsafeIDsAndInvalidRoles(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	record := application.NewRecordMessage(f.deps)

	_, err := record.Execute(ctx, "vec", application.MessageInput{SessionID: "../s", Kind: models.SessionChat, Role: models.RoleUser, Content: "x"})
	assert.ErrorIs(t, err, berrors.ErrInvalidID)

	_, err = record.Execute(ctx, "vec", application.MessageInput{Kind: models.SessionChat, Role: models.Role("root"), Content: "x"})
	assert.ErrorIs(t, err, berrors.ErrInvalidSession)
	assert.Empty(t, f.stores.stores["vec"].messages)
}

func TestSearchSessionsFindsPastMessagesOfBothKinds(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	record := application.NewRecordMessage(f.deps)
	_, err := record.Execute(ctx, "vec", application.MessageInput{Kind: models.SessionChat, Role: models.RoleUser, Content: "factura de marzo"})
	require.NoError(t, err)
	_, err = record.Execute(ctx, "vec", application.MessageInput{Kind: models.SessionCron, Role: models.RoleAssistant, Content: "factura pagada"})
	require.NoError(t, err)
	_, err = record.Execute(ctx, "vec", application.MessageInput{Kind: models.SessionChat, Role: models.RoleUser, Content: "otra cosa"})
	require.NoError(t, err)

	hits, err := application.NewSearchSessions(f.deps).Execute(ctx, "vec", "factura", 10)
	require.NoError(t, err)
	require.Len(t, hits, 2)
	kinds := []models.SessionKind{hits[0].Kind, hits[1].Kind}
	assert.ElementsMatch(t, []models.SessionKind{models.SessionChat, models.SessionCron}, kinds)
	assert.True(t, strings.Contains(hits[0].Content, "factura") || strings.Contains(hits[1].Content, "factura"))
}

func TestSearchSessionsRejectsUnknownBot(t *testing.T) {
	f := newMemFixture(t, 40)
	_, err := application.NewSearchSessions(f.deps).Execute(context.Background(), "ghost", "x", 5)
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)
	assert.Empty(t, f.stores.opened)
}

// After the bot switches embeddings models, its old chunks are not ranked by vector, are counted as stale, and the search
// falls back to the lexical ranking, which still answers.
func TestSearchMemoryCountsChunksOfAnotherModelAsStale(t *testing.T) {
	f := newMemFixture(t, 200)
	ctx := context.Background()
	_, err := application.NewSaveMemory(f.deps).Execute(ctx, "vec", "alpha note about invoices")
	require.NoError(t, err)

	next := models.ModelRef{ProviderID: "p", Model: "emb-2"}
	bot, err := models.NewBot("vec", models.BotSpec{Name: "Vec", Chat: models.ModelRef{ProviderID: "p", Model: "chat"}, Embedding: next, Workdir: "/work/vec"})
	require.NoError(t, err)
	f.repo.bots["vec"] = bot

	calls := f.embedder.calls
	search, err := application.NewSearchMemory(f.deps).Execute(ctx, "vec", "alpha", 5)
	require.NoError(t, err)
	assert.Equal(t, 1, search.StaleChunks, "the chunk was made with the previous model")
	assert.Equal(t, application.SearchLexical, search.Mode, "no chunk has a vector for the current model")
	assert.Equal(t, calls, f.embedder.calls, "the query is not embedded when no chunk can be ranked by vector")
	require.Len(t, search.Hits, 1, "the lexical ranking still answers")
	assert.Equal(t, "alpha note about invoices", search.Hits[0].Text)

	_, err = application.NewSaveMemory(f.deps).Execute(ctx, "vec", "beta note")
	require.NoError(t, err)
	search, err = application.NewSearchMemory(f.deps).Execute(ctx, "vec", "beta", 5)
	require.NoError(t, err)
	assert.Equal(t, application.SearchHybrid, search.Mode, "a chunk with a vector for the current model ranks")
	assert.Equal(t, 1, search.StaleChunks, "the older chunk stays stale")
	require.NotEmpty(t, search.Hits)
	assert.Equal(t, "beta note", search.Hits[0].Text)
}

func TestSearchMemoryOfBotWithoutEmbeddingsHasNoStaleChunks(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	_, err := application.NewSaveMemory(f.deps).Execute(ctx, "lex", "alpha note")
	require.NoError(t, err)

	search, err := application.NewSearchMemory(f.deps).Execute(ctx, "lex", "alpha", 3)
	require.NoError(t, err)
	assert.Equal(t, 0, search.StaleChunks, "a bot without an embeddings model has no current model to be stale against")
}
