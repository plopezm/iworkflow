package bots_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// TestWriteFromAStaleCopyKeepsTheMarkSetMeanwhile: a pause or an edit reads the schedule, then a run_now from a marked
// conversation marks it, and the pause is written from the copy read before the mark. The mark stays.
func TestWriteFromAStaleCopyKeepsTheMarkSetMeanwhile(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	created, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: "Inbox", Prompt: "Check the inbox.", When: "cada hora"})
	require.NoError(t, err)
	stale, err := f.repo.GetSchedule(ctx, "alpha", created.ID())
	require.NoError(t, err)

	// The run_now starts with no scheduler running, so it only stores the mark and then reports the scheduler stopped.
	withoutScheduler := f.deps
	withoutScheduler.Scheduler = nil
	marked := application.WithScheduleAuthor(ctx, models.ScheduleAuthor{Bot: true, Marked: true})
	_, err = application.NewRunScheduleNow(withoutScheduler).Execute(marked, "alpha", created.ID())
	require.ErrorIs(t, err, berrors.ErrSchedulerStopped)
	now, err := f.repo.GetSchedule(ctx, "alpha", created.ID())
	require.NoError(t, err)
	require.True(t, now.InheritsMark(), "the run_now stored the mark")

	require.NoError(t, f.repo.UpdateSchedule(ctx, stale.Pause(schNow(t))), "the pause is written from the copy read before the mark")

	after, err := f.repo.GetSchedule(ctx, "alpha", created.ID())
	require.NoError(t, err)
	assert.True(t, after.Paused(), "the pause was saved")
	assert.True(t, after.InheritsMark(), "the mark set meanwhile is not erased by the stale write")
}
