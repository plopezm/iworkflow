package bots_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

var changeStoreNow = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

// newChange builds a valid change of a memory, created at changeStoreNow plus the given minutes.
func newChange(t *testing.T, id string, action models.ChangeAction, key string, minutes int) models.Change {
	t.Helper()
	spec := models.ChangeSpec{ID: id, Entity: models.EntityMemory, Key: key, Action: action, Actor: models.ActorBot}
	switch action {
	case models.ActionCreate:
		spec.After = `{"id":"` + key + `"}`
	case models.ActionUpdate:
		spec.Before, spec.After = `{"v":1}`, `{"v":2}`
	case models.ActionDelete:
		spec.Before = `{"id":"` + key + `"}`
	}
	change, err := models.NewChange(spec, changeStoreNow.Add(time.Duration(minutes)*time.Minute))
	require.NoError(t, err)
	return change
}

func TestChangeLogListsNewestFirstAndFindsTheLatestOfAnEntity(t *testing.T) {
	ctx := context.Background()
	store := openBotFile(t, newStores(t), "bot1")
	first := newChange(t, "c1", models.ActionCreate, "m1", 0)
	second := newChange(t, "c2", models.ActionUpdate, "m1", 1)
	other := newChange(t, "c3", models.ActionCreate, "m2", 2)
	for _, change := range []models.Change{first, second, other} {
		require.NoError(t, store.RecordChange(ctx, change))
	}

	listed, err := store.ListChanges(ctx, 10)
	require.NoError(t, err)
	require.Len(t, listed, 3)
	assert.Equal(t, "c3", listed[0].ID(), "the newest change comes first")
	assert.Equal(t, "c1", listed[2].ID())
	assert.Equal(t, second.After(), listed[1].After(), "snapshots come back as they were stored")
	assert.Equal(t, changeStoreNow.Add(time.Minute), listed[1].At())

	limited, err := store.ListChanges(ctx, 1)
	require.NoError(t, err)
	require.Len(t, limited, 1)
	assert.Equal(t, "c3", limited[0].ID())

	latest, err := store.LatestChangeOf(ctx, models.EntityMemory, "m1")
	require.NoError(t, err)
	assert.Equal(t, "c2", latest.ID(), "the latest change of m1 is its update")

	_, err = store.LatestChangeOf(ctx, models.EntitySkill, "m1")
	assert.True(t, errors.Is(err, berrors.ErrChangeNotFound), "an entity with no change has none")
}

func TestChangeLogGetsAChangeAndRefusesUnknownAndDuplicateIDs(t *testing.T) {
	ctx := context.Background()
	store := openBotFile(t, newStores(t), "bot1")
	change := newChange(t, "c1", models.ActionCreate, "m1", 0)
	require.NoError(t, store.RecordChange(ctx, change))

	got, err := store.GetChange(ctx, "c1")
	require.NoError(t, err)
	assert.Equal(t, change.Before(), got.Before())
	assert.Equal(t, change.After(), got.After())
	assert.Equal(t, models.ActorBot, got.Actor())

	_, err = store.GetChange(ctx, "missing")
	assert.True(t, errors.Is(err, berrors.ErrChangeNotFound))

	err = store.RecordChange(ctx, change)
	assert.Error(t, err, "a change id is recorded once")
}

func TestChangeLogMarksAChangeRevertedOnlyOnce(t *testing.T) {
	ctx := context.Background()
	store := openBotFile(t, newStores(t), "bot1")
	require.NoError(t, store.RecordChange(ctx, newChange(t, "c1", models.ActionCreate, "m1", 0)))

	require.NoError(t, store.MarkChangeReverted(ctx, "c1", "c2"))
	got, err := store.GetChange(ctx, "c1")
	require.NoError(t, err)
	assert.True(t, got.Reverted())
	assert.Equal(t, "c2", got.RevertedBy())

	err = store.MarkChangeReverted(ctx, "c1", "c3")
	assert.True(t, errors.Is(err, berrors.ErrChangeReverted), "the mark is set at most once")
	err = store.MarkChangeReverted(ctx, "missing", "c3")
	assert.True(t, errors.Is(err, berrors.ErrChangeNotFound))
}

func TestLearningStateStartsAtZeroAndStoresTheCounter(t *testing.T) {
	ctx := context.Background()
	store := openBotFile(t, newStores(t), "bot1")

	turns, err := store.TurnsSinceChange(ctx)
	require.NoError(t, err)
	assert.Zero(t, turns)

	require.NoError(t, store.SetTurnsSinceChange(ctx, 7))
	require.NoError(t, store.SetTurnsSinceChange(ctx, 3))
	turns, err = store.TurnsSinceChange(ctx)
	require.NoError(t, err)
	assert.Equal(t, 3, turns, "the last value set is the one read")
}

func TestTransactCommitsEveryWriteOfItsWork(t *testing.T) {
	ctx := context.Background()
	store := openBotFile(t, newStores(t), "bot1")
	memory := newMemoryFor(t, "m1", "remember this")

	err := store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		if err := tx.CreateMemory(ctx, memory, nil); err != nil {
			return err
		}
		if err := tx.RecordChange(ctx, newChange(t, "c1", models.ActionCreate, "m1", 0)); err != nil {
			return err
		}
		return tx.SetTurnsSinceChange(ctx, 0)
	})
	require.NoError(t, err)

	_, err = store.GetMemory(ctx, "m1")
	require.NoError(t, err)
	_, err = store.GetChange(ctx, "c1")
	require.NoError(t, err)
}

func TestTransactUndoesEveryWriteWhenWorkFails(t *testing.T) {
	ctx := context.Background()
	store := openBotFile(t, newStores(t), "bot1")
	require.NoError(t, store.SetTurnsSinceChange(ctx, 4))
	failure := errors.New("the change could not be recorded")

	err := store.Transact(ctx, func(tx outbound.MemoryChangeStore) error {
		if err := tx.CreateMemory(ctx, newMemoryFor(t, "m1", "half written"), nil); err != nil {
			return err
		}
		if err := tx.SetTurnsSinceChange(ctx, 0); err != nil {
			return err
		}
		return failure
	})
	require.ErrorIs(t, err, failure)

	_, err = store.GetMemory(ctx, "m1")
	assert.True(t, errors.Is(err, berrors.ErrMemoryNotFound), "the memory written before the failure is undone")
	turns, err := store.TurnsSinceChange(ctx)
	require.NoError(t, err)
	assert.Equal(t, 4, turns, "the counter written before the failure is undone")
}

// newStores opens the memory files of the test in a fresh folder.
func newStores(t *testing.T) *persistence.MemoryStores {
	t.Helper()
	stores, err := persistence.NewMemoryStores(t.TempDir())
	require.NoError(t, err)
	return stores
}

// newMemoryFor builds a memory with the given id and content, stamped at changeStoreNow.
func newMemoryFor(t *testing.T, id string, content string) models.Memory {
	t.Helper()
	memory, err := models.NewMemory(id, content, changeStoreNow)
	require.NoError(t, err)
	return memory
}
