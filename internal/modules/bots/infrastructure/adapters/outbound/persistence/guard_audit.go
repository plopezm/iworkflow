package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/gen"
)

// GuardAudit is the audit trail of the guard, stored in the main database. Every event the guard records is kept: the
// permission requests are pruned, the trail is not. A failed write is returned to the guard, which then refuses the
// action, so an event that cannot be recorded is never allowed.
type GuardAudit struct {
	queries *gen.Queries
}

var _ guard.Auditor = (*GuardAudit)(nil)

// NewGuardAudit builds the trail on an open database.
func NewGuardAudit(db *sql.DB) *GuardAudit { return &GuardAudit{queries: gen.New(db)} }

// Record implements guard.Auditor. The error of the event is kept as its text.
func (a *GuardAudit) Record(ctx context.Context, event guard.Event) error {
	err := a.queries.InsertGuardAudit(ctx, gen.InsertGuardAuditParams{
		OccurredAt:    event.Time.UnixNano(),
		Actor:         event.Actor,
		Action:        string(event.Action),
		Target:        event.Target,
		Outcome:       string(event.Outcome),
		Decision:      string(event.Decision),
		DecidedBy:     event.DecidedBy,
		PendingID:     string(event.PendingID),
		Error:         errorText(event.Err),
		RunID:         event.RunID,
		Sandboxed:     boolInt(event.Sandboxed),
		ExitCode:      int64(event.ExitCode),
		DurationNanos: int64(event.Duration),
		TimedOut:      boolInt(event.TimedOut),
	})
	if err != nil {
		return fmt.Errorf("record guard event: %w", err)
	}
	return nil
}

// List returns the newest limit events, oldest first. A limit of zero or less, or above 1024, reads 1024 events.
func (a *GuardAudit) List(ctx context.Context, limit int) ([]guard.Event, error) {
	rows, err := a.queries.ListGuardAudit(ctx, int64(clampLimit(limit)))
	if err != nil {
		return nil, fmt.Errorf("list guard events: %w", err)
	}
	events := make([]guard.Event, 0, len(rows))
	for _, row := range rows {
		events = append(events, guard.Event{
			Time:      time.Unix(0, row.OccurredAt).UTC(),
			Actor:     row.Actor,
			Action:    guard.Action(row.Action),
			Target:    row.Target,
			Outcome:   guard.Outcome(row.Outcome),
			Decision:  guard.Decision(row.Decision),
			DecidedBy: row.DecidedBy,
			PendingID: guard.PendingID(row.PendingID),
			Err:       errorOf(row.Error),
			RunID:     row.RunID,
			Sandboxed: row.Sandboxed == 1,
			ExitCode:  int(row.ExitCode),
			Duration:  time.Duration(row.DurationNanos),
			TimedOut:  row.TimedOut == 1,
		})
	}
	return events, nil
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// errorOf restores the error of a stored event as an error with the same text. The chain is not kept.
func errorOf(text string) error {
	if text == "" {
		return nil
	}
	return errors.New(text)
}
