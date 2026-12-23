package application

import (
	"context"

	"iworkflow/internal/modules/bots/domain/models"
)

// scheduleAuthorKey is the context key of the author of a schedule change.
type scheduleAuthorKey struct{}

// WithScheduleAuthor returns ctx carrying who changes the schedules the use cases are asked to change. The bot's tool sets
// it; a call without it is the user's (the screens).
func WithScheduleAuthor(ctx context.Context, author models.ScheduleAuthor) context.Context {
	return context.WithValue(ctx, scheduleAuthorKey{}, author)
}

// scheduleAuthorOf returns the author of the change ctx carries; the user when none is set.
func scheduleAuthorOf(ctx context.Context) models.ScheduleAuthor {
	author, _ := ctx.Value(scheduleAuthorKey{}).(models.ScheduleAuthor)
	return author
}
