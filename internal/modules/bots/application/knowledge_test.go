package application_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func newKnowledgeUses(f memFixture) application.KnowledgeUses {
	return application.NewKnowledgeUses(f.deps.By(models.ActorBot))
}

func TestIngestTextStoresTheSourceItsChunksAndTheChange(t *testing.T) {
	f := newMemFixture(t, 12)
	ctx := context.Background()

	write, err := newKnowledgeUses(f).Ingest.Execute(ctx, "vec", models.KnowledgeText, "Sprint notes", "alpha one\n\nbeta two\n\ngamma three")
	require.NoError(t, err)
	assert.Equal(t, "text: Sprint notes", write.Source.Label())
	assert.Equal(t, 3, write.Chunks)
	assert.True(t, write.Embedded, "the bot has an embeddings model, so the chunks carry vectors")
	assert.False(t, write.Replaced)
	assert.False(t, write.Cut)

	store := f.stores.stores["vec"]
	require.Len(t, store.chunks[write.Source.ID()], 3)
	require.Len(t, store.changes, 1)
	assert.Equal(t, models.EntityMemory, store.changes[0].Entity(), "the source is recorded as a memory change")
	assert.Equal(t, models.ActionCreate, store.changes[0].Action())
	assert.Equal(t, models.ActorBot, store.changes[0].Actor(), "the bot's own writes are recorded as the bot's")
}

func TestIngestingTheSameSourceAgainReplacesItsChunks(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	uses := newKnowledgeUses(f)
	const page = "https://docs.example.com/guide"

	first, err := uses.Ingest.Execute(ctx, "vec", models.KnowledgeURL, page, "alpha note")
	require.NoError(t, err)
	f.clock.at = memNow.Add(time.Hour)
	second, err := uses.Ingest.Execute(ctx, "vec", models.KnowledgeURL, page, "beta gamma")
	require.NoError(t, err)

	assert.True(t, second.Replaced)
	assert.Equal(t, first.Source.ID(), second.Source.ID(), "the same source keeps its id")
	chunks := f.stores.stores["vec"].chunks[first.Source.ID()]
	require.Len(t, chunks, 1)
	assert.Equal(t, "beta gamma", chunks[0].Text, "old chunks are replaced")

	listed, err := uses.List.Execute(ctx, "vec")
	require.NoError(t, err)
	assert.Len(t, listed, 1, "one source, not two")
	assert.Len(t, f.stores.stores["vec"].changes, 2)
	assert.Equal(t, models.ActionUpdate, f.stores.stores["vec"].changes[1].Action())
}

func TestIngestCutsLongContentAndSaysSo(t *testing.T) {
	f := newMemFixture(t, 40)
	long := strings.Repeat("a", models.MaxKnowledgeLength+10)

	write, err := newKnowledgeUses(f).Ingest.Execute(context.Background(), "lex", models.KnowledgeText, "Long", long)
	require.NoError(t, err)
	assert.True(t, write.Cut)
	stored := f.stores.stores["lex"].memories[write.Source.ID()].Content()
	assert.Equal(t, models.MaxKnowledgeLength, utf8.RuneCountInString(stored), "the source keeps the first characters")
}

func TestIngestRefusesTheSourceThatWouldPassTheLimitAndStillReplacesOne(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	uses := newKnowledgeUses(f)
	for i := 0; i < models.MaxKnowledgeSources; i++ {
		_, err := uses.Ingest.Execute(ctx, "lex", models.KnowledgeText, fmt.Sprintf("note %d", i), "alpha")
		require.NoError(t, err)
	}

	_, err := uses.Ingest.Execute(ctx, "lex", models.KnowledgeText, "one too many", "alpha")
	assert.ErrorIs(t, err, berrors.ErrKnowledgeLimit)
	assert.ErrorContains(t, err, fmt.Sprint(models.MaxKnowledgeSources), "the error says the limit")
	listed, err := uses.List.Execute(ctx, "lex")
	require.NoError(t, err)
	assert.Len(t, listed, models.MaxKnowledgeSources, "a refused source is not stored")

	_, err = uses.Ingest.Execute(ctx, "lex", models.KnowledgeText, "note 0", "beta")
	assert.NoError(t, err, "a source that already exists is replaced at the limit")
}

func TestIngestRejectsEmptyContentAndBadLocatorBeforeAnyChange(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	uses := newKnowledgeUses(f)

	_, err := uses.Ingest.Execute(ctx, "lex", models.KnowledgeText, "Notes", "  ")
	assert.ErrorIs(t, err, berrors.ErrInvalidKnowledge)
	_, err = uses.Ingest.Execute(ctx, "lex", models.KnowledgeURL, "ftp://example.com/a", "text")
	assert.ErrorIs(t, err, berrors.ErrInvalidKnowledge)

	if store := f.stores.stores["lex"]; store != nil {
		assert.Empty(t, store.memories, "rejected input stores nothing")
		assert.Empty(t, store.changes)
	}
}

func TestRemoveKnowledgeDeletesTheSourceAndRecordsTheChange(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	uses := newKnowledgeUses(f)
	write, err := uses.Ingest.Execute(ctx, "vec", models.KnowledgeText, "Notes", "alpha note")
	require.NoError(t, err)

	removed, err := uses.Remove.Execute(ctx, "vec", write.Source.ID())
	require.NoError(t, err)
	assert.Equal(t, write.Source.ID(), removed.ID())

	store := f.stores.stores["vec"]
	assert.Empty(t, store.memories)
	assert.Empty(t, store.chunks[write.Source.ID()])
	last := store.changes[len(store.changes)-1]
	assert.Equal(t, models.ActionDelete, last.Action())

	_, err = uses.Remove.Execute(ctx, "vec", write.Source.ID())
	assert.ErrorIs(t, err, berrors.ErrKnowledgeNotFound)
}

func TestRemoveKnowledgeRefusesAMemoryThatIsNoSource(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	saved, err := application.NewSaveMemory(f.deps).Execute(ctx, "vec", "alpha note")
	require.NoError(t, err)

	_, err = newKnowledgeUses(f).Remove.Execute(ctx, "vec", saved.Memory.ID())
	assert.ErrorIs(t, err, berrors.ErrKnowledgeNotFound)
	assert.Contains(t, f.stores.stores["vec"].memories, saved.Memory.ID(), "the memory is kept")
}

func TestSearchMemoryNamesTheSourceOfAKnowledgeHit(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	source, err := newKnowledgeUses(f).Ingest.Execute(ctx, "lex", models.KnowledgeURL, "https://docs.example.com/guide", "alpha guide")
	require.NoError(t, err)
	note, err := application.NewSaveMemory(f.deps).Execute(ctx, "lex", "alpha note")
	require.NoError(t, err)

	found, err := application.NewSearchMemory(f.deps.By(models.ActorBot)).Execute(ctx, "lex", "alpha", 5)
	require.NoError(t, err)
	labels := map[string]string{}
	for _, hit := range found.Hits {
		labels[hit.MemoryID] = hit.Source.Label()
	}
	assert.Equal(t, "url: https://docs.example.com/guide", labels[source.Source.ID()])
	assert.Equal(t, "", labels[note.Memory.ID()], "a plain memory has no source")
}

// A source that cannot be named does not fail the search: the hits are still returned, flagged with why they carry no source.
func TestSearchMemoryKeepsItsHitsWhenTheSourcesCannotBeRead(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	_, err := newKnowledgeUses(f).Ingest.Execute(ctx, "lex", models.KnowledgeURL, "https://docs.example.com/guide", "alpha guide")
	require.NoError(t, err)
	f.stores.stores["lex"].listSourcesErr = errors.New("sources unreadable")

	found, err := application.NewSearchMemory(f.deps.By(models.ActorBot)).Execute(ctx, "lex", "alpha", 5)
	require.NoError(t, err, "a labelling failure does not fail the search")
	assert.NotEmpty(t, found.Hits, "the matching text is still returned")
	assert.ErrorContains(t, found.LabelError, "sources unreadable")
}

// Undoing the removal of a source brings the source back with its kind and its locator, not only its text.
func TestUndoingTheRemovalOfASourceBringsItBackWithItsKind(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	uses := newKnowledgeUses(f)
	write, err := uses.Ingest.Execute(ctx, "vec", models.KnowledgeText, "Notes", "alpha note")
	require.NoError(t, err)
	_, err = uses.Remove.Execute(ctx, "vec", write.Source.ID())
	require.NoError(t, err)
	store := f.stores.stores["vec"]
	removal := store.changes[len(store.changes)-1]

	_, err = application.NewRevertChange(f.deps.By(models.ActorUser)).Execute(ctx, "vec", removal.ID())
	require.NoError(t, err)

	assert.Equal(t, "alpha note", store.memories[write.Source.ID()].Content(), "the text comes back")
	listed, err := uses.List.Execute(ctx, "vec")
	require.NoError(t, err)
	require.Len(t, listed, 1, "the source comes back")
	assert.Equal(t, write.Source.ID(), listed[0].ID())
	assert.Equal(t, models.KnowledgeText, listed[0].Kind())
}

// Undoing the removal of a web source keeps its web origin: the address it was read from is the source again.
func TestUndoingTheRemovalOfAWebSourceKeepsItsWebOrigin(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	uses := newKnowledgeUses(f)
	const address = "https://docs.example.com/guide"
	write, err := uses.Ingest.Execute(ctx, "vec", models.KnowledgeURL, address, "alpha guide")
	require.NoError(t, err)
	_, err = uses.Remove.Execute(ctx, "vec", write.Source.ID())
	require.NoError(t, err)
	store := f.stores.stores["vec"]
	removal := store.changes[len(store.changes)-1]

	_, err = application.NewRevertChange(f.deps.By(models.ActorUser)).Execute(ctx, "vec", removal.ID())
	require.NoError(t, err)

	listed, err := uses.List.Execute(ctx, "vec")
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, models.KnowledgeURL, listed[0].Kind(), "the web origin is kept")
	assert.Equal(t, address, listed[0].Locator(), "the address the page was read from is kept")
}

// A folder is removed for good: its files are not restored one by one, so an undo of its removal is refused and restores nothing.
func TestUndoingTheRemovalOfAFolderIsRefusedAndRestoresNothing(t *testing.T) {
	f := newMemFixture(t, 40)
	ctx := context.Background()
	uses := newKnowledgeUses(f)
	folder, err := uses.Folder.Execute(ctx, "vec", "/work/vec/docs", []application.FolderFileText{{Name: "a.md", Content: "alpha first"}})
	require.NoError(t, err)
	_, err = uses.Remove.Execute(ctx, "vec", folder.Source.ID())
	require.NoError(t, err)
	store := f.stores.stores["vec"]
	changes := store.changes
	memoriesAfterRemoval := len(store.memories)
	// The removal recorded the folder's own memory as a delete (this fake keeps no folder files, so no file delete is recorded here).
	var removals []models.Change
	for _, change := range changes {
		if change.Action() == models.ActionDelete {
			removals = append(removals, change)
		}
	}
	require.NotEmpty(t, removals, "the removal is recorded")

	for _, change := range removals {
		_, err = application.NewRevertChange(f.deps.By(models.ActorUser)).Execute(ctx, "vec", change.ID())
		require.ErrorIs(t, err, berrors.ErrInvalidChange, "the undo of change %s is refused", change.ID())
	}
	assert.Len(t, store.memories, memoriesAfterRemoval, "the refused undo writes nothing")
	listed, err := uses.List.Execute(ctx, "vec")
	require.NoError(t, err)
	assert.Empty(t, listed)
}
