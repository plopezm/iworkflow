package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/memorygen"
)

// RecordChange appends a change to the history. A change id that exists already is refused by the table.
func (s *memoryStore) RecordChange(ctx context.Context, change models.Change) error {
	err := s.queries.InsertChange(ctx, memorygen.InsertChangeParams{
		ID: change.ID(), Entity: string(change.Entity()), EntityKey: change.Key(), Action: string(change.Action()),
		Actor: string(change.Actor()), BeforeState: change.Before(), AfterState: change.After(),
		Reverts: change.Reverts(), RevertedBy: change.RevertedBy(), CreatedAt: formatTime(change.At()),
	})
	if err != nil {
		return storageError(err)
	}
	return nil
}

// GetChange fails with ErrChangeNotFound.
func (s *memoryStore) GetChange(ctx context.Context, id string) (models.Change, error) {
	row, err := s.queries.GetChange(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Change{}, berrors.ErrChangeNotFound
	}
	if err != nil {
		return models.Change{}, storageError(err)
	}
	return toChange(row.ID, row.Entity, row.EntityKey, row.Action, row.Actor, row.BeforeState, row.AfterState,
		row.Reverts, row.RevertedBy, row.CreatedAt)
}

// ListChanges returns up to limit changes, the newest first.
func (s *memoryStore) ListChanges(ctx context.Context, limit int) ([]models.Change, error) {
	if limit <= 0 {
		return nil, nil
	}
	rows, err := s.queries.ListChanges(ctx, int64(limit))
	if err != nil {
		return nil, storageError(err)
	}
	changes := make([]models.Change, 0, len(rows))
	for _, row := range rows {
		change, err := toChange(row.ID, row.Entity, row.EntityKey, row.Action, row.Actor, row.BeforeState, row.AfterState,
			row.Reverts, row.RevertedBy, row.CreatedAt)
		if err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, nil
}

// LatestChangeOf returns the newest change of an entity. It fails with ErrChangeNotFound when the entity has none.
func (s *memoryStore) LatestChangeOf(ctx context.Context, entity models.ChangeEntity, key string) (models.Change, error) {
	row, err := s.queries.LatestChangeOfEntity(ctx, memorygen.LatestChangeOfEntityParams{
		Entity: string(entity), EntityKey: key,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return models.Change{}, berrors.ErrChangeNotFound
	}
	if err != nil {
		return models.Change{}, storageError(err)
	}
	return toChange(row.ID, row.Entity, row.EntityKey, row.Action, row.Actor, row.BeforeState, row.AfterState,
		row.Reverts, row.RevertedBy, row.CreatedAt)
}

// MarkChangeReverted sets the revert mark of a change that has none. A mark that is set already is refused with
// ErrChangeReverted; a missing change with ErrChangeNotFound.
func (s *memoryStore) MarkChangeReverted(ctx context.Context, id string, revertedBy string) error {
	changed, err := s.queries.MarkChangeReverted(ctx, memorygen.MarkChangeRevertedParams{RevertedBy: revertedBy, ID: id})
	if err != nil {
		return storageError(err)
	}
	if changed > 0 {
		return nil
	}
	if _, err := s.GetChange(ctx, id); err != nil {
		return err
	}
	return berrors.ErrChangeReverted
}

// TurnsSinceChange returns the learning counter; zero when nothing was stored yet.
func (s *memoryStore) TurnsSinceChange(ctx context.Context) (int, error) {
	turns, err := s.queries.GetTurnsSinceChange(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, storageError(err)
	}
	return int(turns), nil
}

// SetTurnsSinceChange stores the learning counter.
func (s *memoryStore) SetTurnsSinceChange(ctx context.Context, turns int) error {
	if err := s.queries.SetTurnsSinceChange(ctx, int64(turns)); err != nil {
		return storageError(err)
	}
	return nil
}

// toChange rebuilds a stored change through the domain constructor, so a row that breaks an invariant is reported.
func toChange(id, entity, key, action, actor, before, after, reverts, revertedBy, createdAt string) (models.Change, error) {
	at, err := parseTime(createdAt)
	if err != nil {
		return models.Change{}, storageError(fmt.Errorf("stored change %s: %w", id, err))
	}
	change, err := models.RestoreChange(models.ChangeSpec{
		ID: id, Entity: models.ChangeEntity(entity), Key: key, Action: models.ChangeAction(action),
		Actor: models.ChangeActor(actor), Before: before, After: after, Reverts: reverts,
	}, revertedBy, at)
	if err != nil {
		return models.Change{}, fmt.Errorf("%w: stored change %s: %w", berrors.ErrMemoryStorage, id, err)
	}
	return change, nil
}
