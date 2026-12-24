package bots_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// strPtr returns a pointer to s, for the optional fields of an edit.
func strPtr(s string) *string { return &s }

func TestCreateScheduleReadsTheWhenAndAttachesItsSkills(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()

	schedule, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{
		Name: "Inbox", Prompt: "Check the inbox.", When: "cada día a las 9:00", Skills: []string{"triage", "probe"},
	})
	require.NoError(t, err)
	assert.Equal(t, models.ScheduleRecurring, schedule.Kind())
	assert.Equal(t, "0 9 * * *", schedule.Cron())
	assert.ElementsMatch(t, []string{"triage", "probe"}, schedule.Skills())
	assert.False(t, schedule.Paused())
	assert.False(t, schedule.Completed())

	views, err := f.list.Execute(ctx, "alpha")
	require.NoError(t, err)
	require.Len(t, views, 1)
	madrid := schNow(t).Location()
	assert.True(t, views[0].NextRun.Equal(time.Date(2026, 12, 24, 9, 0, 0, 0, madrid)), "the next run is tomorrow at 09:00 in Madrid, got %s", views[0].NextRun)
}

func TestCreateScheduleRefusesInvalidInputAndStoresNothing(t *testing.T) {
	cases := []struct {
		name  string
		bot   string
		input application.ScheduleInput
		want  error
	}{
		{name: "empty name", bot: "alpha", input: application.ScheduleInput{Name: " ", Prompt: "x", When: "cada hora"}, want: berrors.ErrInvalidSchedule},
		{name: "empty prompt", bot: "alpha", input: application.ScheduleInput{Name: "n", Prompt: "", When: "cada hora"}, want: berrors.ErrInvalidSchedule},
		{name: "prompt too long", bot: "alpha", input: application.ScheduleInput{Name: "n", Prompt: strings.Repeat("p", 4001), When: "cada hora"}, want: berrors.ErrInvalidSchedule},
		{name: "unknown skill", bot: "alpha", input: application.ScheduleInput{Name: "n", Prompt: "x", When: "cada hora", Skills: []string{"missing"}}, want: berrors.ErrInvalidSchedule},
		{name: "too many skills", bot: "alpha", input: application.ScheduleInput{Name: "n", Prompt: "x", When: "cada hora", Skills: []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9", "a10", "a11"}}, want: berrors.ErrInvalidSchedule},
		{name: "cron with an invalid step", bot: "alpha", input: application.ScheduleInput{Name: "n", Prompt: "x", When: "*/0 * * * *"}, want: berrors.ErrInvalidSchedule},
		{name: "cron with a descriptor", bot: "alpha", input: application.ScheduleInput{Name: "n", Prompt: "x", When: "@daily"}, want: berrors.ErrInvalidSchedule},
		{name: "unreadable when", bot: "alpha", input: application.ScheduleInput{Name: "n", Prompt: "x", When: "nunca"}, want: berrors.ErrInvalidSchedule},
		{name: "a time already past", bot: "alpha", input: application.ScheduleInput{Name: "n", Prompt: "x", When: "2026-12-20 10:00"}, want: berrors.ErrInvalidSchedule},
		{name: "unknown bot", bot: "ghost", input: application.ScheduleInput{Name: "n", Prompt: "x", When: "cada hora"}, want: berrors.ErrBotNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSchFixture(t, false)
			_, err := f.create.Execute(context.Background(), tc.bot, tc.input)
			assert.ErrorIs(t, err, tc.want)
			views, listErr := f.list.Execute(context.Background(), "alpha")
			require.NoError(t, listErr)
			assert.Empty(t, views, "a refused schedule is not stored")
		})
	}
}

func TestEachBotKeepsAtMostFiftySchedules(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	for i := 0; i < 50; i++ {
		_, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: fmt.Sprintf("n%d", i), Prompt: "x", When: "cada hora"})
		require.NoError(t, err)
	}
	_, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: "one too many", Prompt: "x", When: "cada hora"})
	assert.ErrorIs(t, err, berrors.ErrScheduleLimit)

	_, err = f.create.Execute(ctx, "beta", application.ScheduleInput{Name: "beta's own", Prompt: "x", When: "cada hora"})
	require.NoError(t, err, "the limit is per bot")
}

func TestSchedulesBelongToTheirBotAndOthersCannotReachThem(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("cada hora")

	_, err := f.edit.Execute(ctx, "beta", schedule.ID(), application.ScheduleEdit{Name: strPtr("hijacked")})
	assert.ErrorIs(t, err, berrors.ErrScheduleNotFound)
	_, err = f.pause.Execute(ctx, "beta", schedule.ID())
	assert.ErrorIs(t, err, berrors.ErrScheduleNotFound)
	assert.ErrorIs(t, f.remove.Execute(ctx, "beta", schedule.ID()), berrors.ErrScheduleNotFound)
	_, err = f.runNow.Execute(ctx, "beta", schedule.ID())
	assert.ErrorIs(t, err, berrors.ErrScheduleNotFound)

	beta, err := f.list.Execute(ctx, "beta")
	require.NoError(t, err)
	assert.Empty(t, beta)
	alpha, err := f.list.Execute(ctx, "alpha")
	require.NoError(t, err)
	require.Len(t, alpha, 1)
	assert.Equal(t, "Morning check", alpha[0].Schedule.Name(), "the refused changes left the schedule alone")
	assert.False(t, alpha[0].Schedule.Paused())
}

func TestPauseResumeAndEditKeepTheScheduleConsistent(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("cada hora", "triage")

	paused, err := f.pause.Execute(ctx, "alpha", schedule.ID())
	require.NoError(t, err)
	assert.True(t, paused.Paused())

	edited, err := f.edit.Execute(ctx, "alpha", schedule.ID(), application.ScheduleEdit{When: strPtr("cada 30 minutos")})
	require.NoError(t, err)
	assert.Equal(t, "*/30 * * * *", edited.Cron())
	assert.True(t, edited.Paused(), "editing does not resume a paused schedule")
	assert.Equal(t, []string{"triage"}, edited.Skills(), "skills not named in the edit are kept")

	edited, err = f.edit.Execute(ctx, "alpha", schedule.ID(), application.ScheduleEdit{Skills: &[]string{"probe"}, Name: strPtr("Disk")})
	require.NoError(t, err)
	assert.Equal(t, []string{"probe"}, edited.Skills())
	assert.Equal(t, "Disk", edited.Name())
	assert.Equal(t, "*/30 * * * *", edited.Cron(), "the when is kept when the edit does not name it")

	_, err = f.edit.Execute(ctx, "alpha", schedule.ID(), application.ScheduleEdit{Prompt: strPtr("")})
	assert.ErrorIs(t, err, berrors.ErrInvalidSchedule)

	resumed, err := f.resume.Execute(ctx, "alpha", schedule.ID())
	require.NoError(t, err)
	assert.False(t, resumed.Paused())
}

func TestDeleteRemovesTheSchedule(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()
	schedule := f.oneSchedule("cada hora")

	require.NoError(t, f.remove.Execute(ctx, "alpha", schedule.ID()))
	views, err := f.list.Execute(ctx, "alpha")
	require.NoError(t, err)
	assert.Empty(t, views)
	assert.ErrorIs(t, f.remove.Execute(ctx, "alpha", schedule.ID()), berrors.ErrScheduleNotFound)
}

func TestNotifyStoresAnInAppNotificationForItsBotOnly(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()

	note, err := f.notify.Execute(ctx, "alpha", "Inbox", "3 urgent messages")
	require.NoError(t, err)
	assert.Equal(t, "alpha", note.BotID())
	assert.Equal(t, "Inbox", note.Title())
	assert.Equal(t, "3 urgent messages", note.Body())

	mine, err := f.notes.Execute(ctx, "alpha", 10)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, note.ID(), mine[0].ID())

	theirs, err := f.notes.Execute(ctx, "beta", 10)
	require.NoError(t, err)
	assert.Empty(t, theirs, "a notification is only listed for the bot that sent it")
}

func TestNotifyRefusesInvalidTextAndUnknownBots(t *testing.T) {
	f := newSchFixture(t, false)
	ctx := context.Background()

	_, err := f.notify.Execute(ctx, "alpha", "  ", "body")
	assert.ErrorIs(t, err, berrors.ErrInvalidNotification)
	_, err = f.notify.Execute(ctx, "alpha", strings.Repeat("t", 201), "body")
	assert.ErrorIs(t, err, berrors.ErrInvalidNotification)
	_, err = f.notify.Execute(ctx, "alpha", "title", "")
	assert.ErrorIs(t, err, berrors.ErrInvalidNotification)
	_, err = f.notify.Execute(ctx, "alpha", "title", strings.Repeat("b", 4001))
	assert.ErrorIs(t, err, berrors.ErrInvalidNotification)
	_, err = f.notify.Execute(ctx, "ghost", "title", "body")
	assert.ErrorIs(t, err, berrors.ErrBotNotFound)

	mine, err := f.notes.Execute(ctx, "alpha", 10)
	require.NoError(t, err)
	assert.Empty(t, mine)
}
