package application_test

import (
	"context"
	"maps"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// fakeChangeState is everything a transaction of the fake file can change, copied before the work so a failed work
// restores it.
type fakeChangeState struct {
	memories map[string]models.Memory
	chunks   map[string][]models.IndexedChunk
	skills   map[string]models.Skill
	changes  []models.Change
	turns    int
}

func (s *fakeMemoryStore) saveState() fakeChangeState {
	return fakeChangeState{
		memories: maps.Clone(s.memories),
		chunks:   maps.Clone(s.chunks),
		skills:   maps.Clone(s.skills),
		changes:  append([]models.Change(nil), s.changes...),
		turns:    s.turns,
	}
}

func (s *fakeMemoryStore) restoreState(state fakeChangeState) {
	s.memories = state.memories
	s.chunks = state.chunks
	s.skills = state.skills
	s.changes = state.changes
	s.turns = state.turns
}

// Transact runs work on the fake itself. When work fails, every change it made is undone, as the real transaction does.
func (s *fakeMemoryStore) Transact(_ context.Context, work func(tx outbound.MemoryChangeStore) error) error {
	saved := s.saveState()
	if err := work(s); err != nil {
		s.restoreState(saved)
		return err
	}
	return nil
}

// RecordChange appends a change. failRecord makes it fail.
func (s *fakeMemoryStore) RecordChange(_ context.Context, change models.Change) error {
	if s.failRecord != nil {
		return s.failRecord
	}
	for _, existing := range s.changes {
		if existing.ID() == change.ID() {
			return berrors.ErrChangeReverted
		}
	}
	s.changes = append(s.changes, change)
	return nil
}

// GetChange fails with ErrChangeNotFound.
func (s *fakeMemoryStore) GetChange(_ context.Context, id string) (models.Change, error) {
	for _, change := range s.changes {
		if change.ID() == id {
			return change, nil
		}
	}
	return models.Change{}, berrors.ErrChangeNotFound
}

// ListChanges returns up to limit changes, the newest first.
func (s *fakeMemoryStore) ListChanges(_ context.Context, limit int) ([]models.Change, error) {
	var out []models.Change
	for i := len(s.changes) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, s.changes[i])
	}
	return out, nil
}

// LatestChangeOf returns the newest change of the entity.
func (s *fakeMemoryStore) LatestChangeOf(_ context.Context, entity models.ChangeEntity, key string) (models.Change, error) {
	for i := len(s.changes) - 1; i >= 0; i-- {
		if s.changes[i].Entity() == entity && s.changes[i].Key() == key {
			return s.changes[i], nil
		}
	}
	return models.Change{}, berrors.ErrChangeNotFound
}

// MarkChangeReverted sets the revert mark of a change that has none.
func (s *fakeMemoryStore) MarkChangeReverted(_ context.Context, id string, revertedBy string) error {
	for i, change := range s.changes {
		if change.ID() != id {
			continue
		}
		marked, err := change.MarkReverted(revertedBy)
		if err != nil {
			return err
		}
		s.changes[i] = marked
		return nil
	}
	return berrors.ErrChangeNotFound
}

// TurnsSinceChange returns the learning counter.
func (s *fakeMemoryStore) TurnsSinceChange(context.Context) (int, error) { return s.turns, nil }

// SetTurnsSinceChange stores the learning counter.
func (s *fakeMemoryStore) SetTurnsSinceChange(_ context.Context, turns int) error {
	s.turns = turns
	return nil
}

// GetStoredMemory returns the memory as the fake holds it, its times in the file's text form.
func (s *fakeMemoryStore) GetStoredMemory(ctx context.Context, id string) (outbound.StoredMemory, error) {
	memory, err := s.GetMemory(ctx, id)
	if err != nil {
		return outbound.StoredMemory{}, err
	}
	return outbound.StoredMemory{
		ID: memory.ID(), Content: memory.Content(),
		CreatedAt: memory.CreatedAt().UTC().Format(time.RFC3339Nano), UpdatedAt: memory.UpdatedAt().UTC().Format(time.RFC3339Nano),
	}, nil
}
