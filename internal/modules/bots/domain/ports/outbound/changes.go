package outbound

import (
	"context"

	"iworkflow/internal/modules/bots/domain/models"
)

// ChangeLog is the history of one bot: every change to its memories and skills, with the mark of the change that
// reverted it. It lives in the bot's own file, next to the entities it describes.
type ChangeLog interface {
	// RecordChange appends a change. Its id must not exist yet.
	RecordChange(ctx context.Context, change models.Change) error
	// GetChange fails with ErrChangeNotFound.
	GetChange(ctx context.Context, id string) (models.Change, error)
	// ListChanges returns up to limit changes, the newest first.
	ListChanges(ctx context.Context, limit int) ([]models.Change, error)
	// LatestChangeOf returns the newest change of an entity. It fails with ErrChangeNotFound when the entity has none.
	LatestChangeOf(ctx context.Context, entity models.ChangeEntity, key string) (models.Change, error)
	// MarkChangeReverted sets the revert mark of a change that has none. It fails with ErrChangeReverted when the mark is
	// already set, and with ErrChangeNotFound when the change does not exist.
	MarkChangeReverted(ctx context.Context, id string, revertedBy string) error
}

// LearningState is the counter behind the reminders that ask the bot to persist what it learned: how many turns have
// passed since the bot last changed its memory or skills.
type LearningState interface {
	// TurnsSinceChange returns the counter; zero when nothing was stored yet.
	TurnsSinceChange(ctx context.Context) (int, error)
	// SetTurnsSinceChange stores the counter.
	SetTurnsSinceChange(ctx context.Context, turns int) error
}

// MemoryChangeStore is what one transaction of a change may use: the memory, the skills, the history and the learning
// counter of the bot. Every call made through it is part of the transaction.
type MemoryChangeStore interface {
	MemoryIndex
	SkillStore
	ChangeLog
	LearningState
}
