package application_test

import (
	"context"
	"sort"

	"iworkflow/internal/modules/bots/domain/models"
)

// ListSessions returns the sessions of the kind, the one written to last first, like the SQLite store. A session with no
// message comes last.
func (s *fakeMemoryStore) ListSessions(_ context.Context, kind models.SessionKind, limit int) ([]models.SessionSummary, error) {
	type row struct {
		summary models.SessionSummary
		last    int
	}
	var rows []row
	for id, session := range s.sessions {
		if session.Kind() != kind {
			continue
		}
		first, last := "", -1
		for i, message := range s.stored {
			if message.SessionID() != id {
				continue
			}
			if message.Role() == models.RoleUser && first == "" {
				first = message.Content()
			}
			last = i
		}
		rows = append(rows, row{summary: models.NewSessionSummary(session, first), last: last})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].last > rows[j].last })
	out := make([]models.SessionSummary, 0, len(rows))
	for _, r := range rows {
		if limit > 0 && len(out) == limit {
			break
		}
		out = append(out, r.summary)
	}
	return out, nil
}
