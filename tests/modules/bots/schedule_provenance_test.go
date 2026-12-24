package bots_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
)

// botChange is the context of a change the bot makes through cronjob_manage; marked says its conversation read the web.
func botChange(marked bool) context.Context {
	return application.WithScheduleAuthor(context.Background(), models.ScheduleAuthor{Bot: true, Marked: marked})
}

// stored reads the schedule of alpha back from the store, so the test sees what a restart would see.
func (f *schFixture) stored(id string) models.Schedule {
	f.t.Helper()
	schedule, err := f.repo.GetSchedule(context.Background(), "alpha", id)
	require.NoError(f.t, err)
	return schedule
}

// TestScheduleCreatedByTheBotFromAMarkedConversationInheritsTheMark: the bot's prompt does not count as the user's, and
// every run of the schedule starts marked. Both are stored.
func TestScheduleCreatedByTheBotFromAMarkedConversationInheritsTheMark(t *testing.T) {
	f := newSchFixture(t, false)
	created, err := f.create.Execute(botChange(true), "alpha", application.ScheduleInput{
		Name: "Digest", Prompt: "Summarize the news.", When: "0 9 * * *",
	})
	require.NoError(t, err)

	assert.True(t, created.PromptByBot())
	assert.True(t, created.InheritsMark())
	stored := f.stored(created.ID())
	assert.True(t, stored.PromptByBot(), "the flags survive the store")
	assert.True(t, stored.InheritsMark())
}

// TestScheduleCreatedByTheBotFromAnUnmarkedConversationOnlyLosesItsSeed: without a mark the bot's prompt still does not
// seed addresses, and the runs are not marked.
func TestScheduleCreatedByTheBotFromAnUnmarkedConversationOnlyLosesItsSeed(t *testing.T) {
	f := newSchFixture(t, false)
	created, err := f.create.Execute(botChange(false), "alpha", application.ScheduleInput{
		Name: "Digest", Prompt: "Summarize the news.", When: "0 9 * * *",
	})
	require.NoError(t, err)

	assert.True(t, created.PromptByBot())
	assert.False(t, created.InheritsMark())
}

// TestUserCreatedScheduleHasNoProvenance: a schedule the user creates is the user's, and unmarked.
func TestUserCreatedScheduleHasNoProvenance(t *testing.T) {
	f := newSchFixture(t, false)
	created := f.oneSchedule("0 9 * * *")

	assert.False(t, created.PromptByBot())
	assert.False(t, created.InheritsMark())
}

// TestBotEditFromAMarkedRunMarksAnyField: a field the bot changes from a marked run marks the schedule.
func TestBotEditFromAMarkedRunMarksAnyField(t *testing.T) {
	f := newSchFixture(t, false)
	created := f.oneSchedule("0 9 * * *")
	name := "Renamed by the bot"

	edited, err := f.edit.Execute(botChange(true), "alpha", created.ID(), application.ScheduleEdit{Name: &name})

	require.NoError(t, err)
	assert.True(t, edited.InheritsMark())
	assert.False(t, edited.PromptByBot(), "a name change does not make the prompt the bot's")
	assert.True(t, f.stored(created.ID()).InheritsMark())
}

// TestBotEditFromAnUnmarkedRunNeverClearsTheMark: once marked, the bot cannot clear the mark, whatever it does later.
func TestBotEditFromAnUnmarkedRunNeverClearsTheMark(t *testing.T) {
	f := newSchFixture(t, false)
	created, err := f.create.Execute(botChange(true), "alpha", application.ScheduleInput{
		Name: "Digest", Prompt: "Summarize the news.", When: "0 9 * * *",
	})
	require.NoError(t, err)
	name := "Still marked"

	edited, err := f.edit.Execute(botChange(false), "alpha", created.ID(), application.ScheduleEdit{Name: &name})

	require.NoError(t, err)
	assert.True(t, edited.InheritsMark())
	assert.True(t, f.stored(created.ID()).InheritsMark())
}

// TestUserEditOfThePromptClearsTheProvenance: the user's edit of the prompt makes it the user's again and clears the mark.
func TestUserEditOfThePromptClearsTheProvenance(t *testing.T) {
	f := newSchFixture(t, false)
	created, err := f.create.Execute(botChange(true), "alpha", application.ScheduleInput{
		Name: "Digest", Prompt: "Summarize the news.", When: "0 9 * * *",
	})
	require.NoError(t, err)
	prompt := "Summarize the inbox instead."

	edited, err := f.edit.Execute(context.Background(), "alpha", created.ID(), application.ScheduleEdit{Prompt: &prompt})

	require.NoError(t, err)
	assert.False(t, edited.PromptByBot())
	assert.False(t, edited.InheritsMark())
	stored := f.stored(created.ID())
	assert.False(t, stored.PromptByBot())
	assert.False(t, stored.InheritsMark())
}

// TestUserNameEditKeepsTheProvenance: a change of the name alone keeps both flags.
func TestUserNameEditKeepsTheProvenance(t *testing.T) {
	f := newSchFixture(t, false)
	created, err := f.create.Execute(botChange(true), "alpha", application.ScheduleInput{
		Name: "Digest", Prompt: "Summarize the news.", When: "0 9 * * *",
	})
	require.NoError(t, err)
	name := "Renamed by the user"

	edited, err := f.edit.Execute(context.Background(), "alpha", created.ID(), application.ScheduleEdit{Name: &name})

	require.NoError(t, err)
	assert.True(t, edited.PromptByBot())
	assert.True(t, edited.InheritsMark())
}

// TestRunNowFromAMarkedConversationMarksTheSchedule: the bot's run_now starts the run marked and marks the schedule.
func TestRunNowFromAMarkedConversationMarksTheSchedule(t *testing.T) {
	f := newSchFixture(t, false)
	f.start()
	created := f.oneSchedule("0 9 * * *")

	_, err := f.runNow.Execute(botChange(true), "alpha", created.ID())

	require.NoError(t, err)
	waitFor(t, "the run starts", func() bool { return len(f.runner.Calls()) == 1 })
	assert.True(t, f.runner.Calls()[0].Marked, "the run starts marked")
	assert.True(t, f.stored(created.ID()).InheritsMark())
}

// TestScheduledRunOfAnInheritingScheduleStartsMarkedWithoutSeeding: the bot's prompt starts the run marked and seeds no
// address; the run's text still carries the prompt.
func TestScheduledRunOfAnInheritingScheduleStartsMarkedWithoutSeeding(t *testing.T) {
	f := newSchFixture(t, false)
	f.start()
	created, err := f.create.Execute(botChange(true), "alpha", application.ScheduleInput{
		Name: "Digest", Prompt: "Summarize https://news.example.com/a", When: "0 9 * * *",
	})
	require.NoError(t, err)

	_, err = f.runNow.Execute(context.Background(), "alpha", created.ID())

	require.NoError(t, err)
	waitFor(t, "the run starts", func() bool { return len(f.runner.Calls()) == 1 })
	call := f.runner.Calls()[0]
	assert.True(t, call.Marked)
	assert.Empty(t, call.Instruction, "the bot's prompt is not the user's words")
	assert.Contains(t, call.Text, "Summarize https://news.example.com/a")
}

// TestUserScheduleRunSeedsItsPromptAndIsNotMarked: the user's prompt is the run's instruction, and the run is unmarked.
func TestUserScheduleRunSeedsItsPromptAndIsNotMarked(t *testing.T) {
	f := newSchFixture(t, false)
	f.start()
	created := f.oneSchedule("0 9 * * *")

	_, err := f.runNow.Execute(context.Background(), "alpha", created.ID())

	require.NoError(t, err)
	waitFor(t, "the run starts", func() bool { return len(f.runner.Calls()) == 1 })
	call := f.runner.Calls()[0]
	assert.False(t, call.Marked)
	assert.Equal(t, "Check the inbox and report what is urgent.", call.Instruction)
}

// TestBotPromptFromAnUnmarkedRunDoesNotSeed: a schedule the bot made from an unmarked conversation does not seed addresses.
func TestBotPromptFromAnUnmarkedRunDoesNotSeed(t *testing.T) {
	f := newSchFixture(t, false)
	f.start()
	created, err := f.create.Execute(botChange(false), "alpha", application.ScheduleInput{
		Name: "Digest", Prompt: "Summarize https://news.example.com/a", When: "0 9 * * *",
	})
	require.NoError(t, err)

	_, err = f.runNow.Execute(context.Background(), "alpha", created.ID())

	require.NoError(t, err)
	waitFor(t, "the run starts", func() bool { return len(f.runner.Calls()) == 1 })
	assert.Empty(t, f.runner.Calls()[0].Instruction)
	assert.False(t, f.runner.Calls()[0].Marked)
}

// TestBotPauseFromAMarkedRunMarksTheSchedule: the bot's pause is a change of a field too, so it marks the schedule.
func TestBotPauseFromAMarkedRunMarksTheSchedule(t *testing.T) {
	f := newSchFixture(t, false)
	created := f.oneSchedule("0 9 * * *")

	paused, err := f.pause.Execute(botChange(true), "alpha", created.ID())

	require.NoError(t, err)
	assert.True(t, paused.InheritsMark())
	assert.True(t, f.stored(created.ID()).InheritsMark())
}
