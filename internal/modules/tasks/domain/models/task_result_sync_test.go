package models_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/domain/models"
)

// A task awaits its result sync only while it awaits review with a pending mark: a mark left on a task that moved on is
// not a pending sync, so the badge and the retry never show or touch it.
func TestAwaitsResultSyncOnlyWhileAwaitingReviewWithAPendingMark(t *testing.T) {
	since := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		status models.TaskStatus
		since  *time.Time
		want   bool
	}{
		{name: "pending while awaiting review", status: models.StatusAwaitingReview, since: &since, want: true},
		{name: "no mark while awaiting review", status: models.StatusAwaitingReview, since: nil, want: false},
		{name: "stale mark after the task went back to running", status: models.StatusRunning, since: &since, want: false},
		{name: "stale mark after a failed finish", status: models.StatusFailed, since: &since, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			task := models.Task{Status: tc.status, ResultPendingSince: tc.since}
			assert.Equal(t, tc.want, task.AwaitsResultSync())
		})
	}
}
