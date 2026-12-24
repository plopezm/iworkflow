package bots_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// TestRunNowMarkSurvivesTheScheduledRun: a bot's run now from a marked conversation marks the schedule; when the schedule
// fires later, the run starts marked and the stored flag is still there. The scheduler must not write back a copy it read
// before the mark.
func TestRunNowMarkSurvivesTheScheduledRun(t *testing.T) {
	t.Run("recurring", func(t *testing.T) {
		f := newSchFixture(t, false)
		f.start()
		created := f.oneSchedule("cada hora")
		// The scheduler reads the new schedule on its own loop: wait until it sleeps on the schedule's firing, so the run now
		// below happens after the scheduler's copy was taken.
		f.awaitTimer()

		_, err := f.runNow.Execute(botChange(true), "alpha", created.ID())
		require.NoError(t, err)
		waitFor(t, "the run now starts", func() bool { return len(f.runner.Calls()) == 1 })

		f.awaitTimer()
		f.clock.Advance(time.Hour)
		waitFor(t, "the scheduled run starts", func() bool { return len(f.runner.Calls()) == 2 })

		assert.True(t, f.runner.Calls()[0].Marked)
		assert.True(t, f.runner.Calls()[1].Marked, "the scheduled run starts marked")
		assert.True(t, f.stored(created.ID()).InheritsMark(), "the stored flag stays")
	})

	t.Run("one-shot", func(t *testing.T) {
		f := newSchFixture(t, false)
		f.start()
		created := f.oneSchedule("en 10 minutos")
		f.awaitTimer()

		_, err := f.runNow.Execute(botChange(true), "alpha", created.ID())
		require.NoError(t, err)
		waitFor(t, "the run now starts", func() bool { return len(f.runner.Calls()) == 1 })

		f.awaitTimer()
		f.clock.Advance(11 * time.Minute)
		waitFor(t, "the one-shot fires", func() bool { return len(f.runner.Calls()) == 2 })
		waitFor(t, "the one-shot is completed", func() bool {
			schedule, err := f.repo.GetSchedule(context.Background(), "alpha", created.ID())
			return err == nil && schedule.Completed()
		})

		assert.True(t, f.runner.Calls()[1].Marked, "the one-shot run starts marked")
		stored := f.stored(created.ID())
		assert.True(t, stored.InheritsMark(), "completing the one-shot does not erase the mark")
		assert.True(t, stored.Completed())
	})
}

// TestFailedMarkReadChangesNothingThroughCronjob: when the conversation's mark cannot be read, cronjob_manage refuses and
// changes nothing: no schedule is created and an existing one keeps its name.
func TestFailedMarkReadChangesNothingThroughCronjob(t *testing.T) {
	ctx := context.Background()
	f := newSchFixture(t, false)
	existing := f.oneSchedule("cada hora")
	bot, err := f.repo.GetBot(ctx, "alpha")
	require.NoError(t, err)
	provider, err := toolsCronJobsWithState(t, f, failingMarks{})
	require.NoError(t, err)
	tool := provider(bot)[0]
	scoped := application.WithRunScope(ctx, application.RunScope{BotID: "alpha", SessionID: "s1"})

	_, err = tool.Execute(scoped, []byte(`{"action":"create","name":"New","prompt":"x","when":"cada hora"}`))
	require.Error(t, err)
	_, err = tool.Execute(scoped, []byte(`{"action":"edit","id":"`+existing.ID()+`","name":"Renamed"}`))
	require.Error(t, err)

	count, err := f.repo.CountSchedules(ctx, "alpha")
	require.NoError(t, err)
	assert.Equal(t, 1, count, "no schedule was created")
	assert.Equal(t, "Morning check", f.stored(existing.ID()).Name(), "the existing schedule is unchanged")
}

// failingMarks is a web state whose mark cannot be read.
type failingMarks struct{}

func (failingMarks) Marked(context.Context, string, string) (bool, error) {
	return false, errors.New("bot file is locked")
}

func (failingMarks) Seen(context.Context, string, string, string) (bool, error) { return false, nil }

func (failingMarks) RecordSeen(context.Context, string, string, []string) error { return nil }

// toolsCronJobsWithState builds cronjob_manage over the fixture's use cases and the given web state.
func toolsCronJobsWithState(t *testing.T, f *schFixture, state tools.WebState) (application.ToolProviderFunc, error) {
	t.Helper()
	return tools.NewCronJobTools(application.NewScheduleUseCases(f.deps), state)
}
