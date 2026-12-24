package bots_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// cancelAfterUpdate is a schedule repository whose caller's context is cancelled right after the first update returns: a
// request cancelled between two writes of one change.
type cancelAfterUpdate struct {
	outbound.ScheduleRepository
	cancel context.CancelFunc
}

func (c cancelAfterUpdate) UpdateSchedule(ctx context.Context, schedule models.Schedule, write models.ScheduleWrite) error {
	err := c.ScheduleRepository.UpdateSchedule(ctx, schedule, write)
	c.cancel()
	return err
}

// consistentMark reports whether a stored schedule holds one of the two states a change leaves it in: the user's prompt with
// no mark, or the bot's prompt with both flags set. A prompt written without its flags is never one of them.
func consistentMark(s models.Schedule) bool {
	userState := s.Prompt() == "Check the inbox and the spam folder." && !s.PromptByBot() && !s.InheritsMark()
	botState := s.Prompt() == "Check the inbox." && s.PromptByBot() && s.InheritsMark()
	return userState || botState
}

// botMarkedSchedule creates a schedule of alpha from a marked bot conversation: prompt "Check the inbox.", both flags set.
func botMarkedSchedule(t *testing.T, f *schFixture) string {
	t.Helper()
	marked := application.WithScheduleAuthor(context.Background(), models.ScheduleAuthor{Bot: true, Marked: true})
	created, err := f.create.Execute(marked, "alpha", application.ScheduleInput{Name: "Inbox", Prompt: "Check the inbox.", When: "cada hora"})
	require.NoError(t, err)
	stored, err := f.repo.GetSchedule(context.Background(), "alpha", created.ID())
	require.NoError(t, err)
	require.True(t, consistentMark(stored), "the fixture starts in the bot's state")
	return created.ID()
}

// A user edit whose context is cancelled between its writes leaves the prompt and its flags together: either both the user's
// change or neither.
func TestEditCancelledBetweenItsWritesKeepsThePromptAndItsMarkTogether(t *testing.T) {
	f := newSchFixture(t, false)
	id := botMarkedSchedule(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	deps := f.deps
	deps.Schedules = cancelAfterUpdate{ScheduleRepository: f.repo, cancel: cancel}

	_, _ = application.NewEditSchedule(deps).Execute(ctx, "alpha", id, application.ScheduleEdit{Prompt: strPtr("Check the inbox and the spam folder.")})

	stored, err := f.repo.GetSchedule(context.Background(), "alpha", id)
	require.NoError(t, err)
	assert.True(t, consistentMark(stored), "the prompt and its flags are written together: prompt %q, by bot %v, mark %v",
		stored.Prompt(), stored.PromptByBot(), stored.InheritsMark())
}

// A pause made from a copy read before the user's edit writes no old prompt: the user's text stays.
func TestStalePauseDoesNotRewriteThePromptTheUserChanged(t *testing.T) {
	f := newSchFixture(t, false)
	id := botMarkedSchedule(t, f)
	ctx := context.Background()
	stale, err := f.repo.GetSchedule(ctx, "alpha", id)
	require.NoError(t, err)
	_ = stale

	_, err = application.NewEditSchedule(f.deps).Execute(ctx, "alpha", id, application.ScheduleEdit{Prompt: strPtr("Check the inbox and the spam folder.")})
	require.NoError(t, err)
	require.NoError(t, f.repo.SetSchedulePaused(ctx, "alpha", id, true, schNow(t), models.ProvenanceChange{}), "a pause from the stale copy")

	after, err := f.repo.GetSchedule(ctx, "alpha", id)
	require.NoError(t, err)
	assert.True(t, after.Paused())
	assert.Equal(t, "Check the inbox and the spam folder.", after.Prompt(), "the stale copy's prompt is not written back")
	assert.False(t, after.PromptByBot() || after.InheritsMark(), "the user's change cleared the flags and a stale write does not restore them")
}

// A change whose context is already cancelled writes nothing: the prompt and the flags stay as they were.
func TestEditWithACancelledContextWritesNothing(t *testing.T) {
	f := newSchFixture(t, false)
	id := botMarkedSchedule(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := application.NewEditSchedule(f.deps).Execute(ctx, "alpha", id, application.ScheduleEdit{Prompt: strPtr("Check the inbox and the spam folder.")})
	require.Error(t, err)

	stored, err := f.repo.GetSchedule(context.Background(), "alpha", id)
	require.NoError(t, err)
	assert.Equal(t, "Check the inbox.", stored.Prompt())
	assert.True(t, stored.PromptByBot() && stored.InheritsMark())
}

// A run reads the schedule while the user and the bot change its prompt and marks: every read holds one of the two consistent
// states, never a prompt with the other state's flags.
func TestScheduledReadsAreNeverAPromptWithAnotherStatesFlags(t *testing.T) {
	f := newSchFixture(t, false)
	id := botMarkedSchedule(t, f)
	ctx := context.Background()
	marked := application.WithScheduleAuthor(ctx, models.ScheduleAuthor{Bot: true, Marked: true})

	var wg sync.WaitGroup
	wg.Add(1)
	torn := make(chan string, 1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			s, err := f.repo.GetSchedule(ctx, "alpha", id)
			if err != nil {
				torn <- err.Error()
				return
			}
			if !consistentMark(s) {
				torn <- s.Prompt()
				return
			}
		}
		torn <- ""
	}()
	for i := 0; i < 100; i++ {
		_, _ = application.NewEditSchedule(f.deps).Execute(ctx, "alpha", id, application.ScheduleEdit{Prompt: strPtr("Check the inbox and the spam folder.")})
		_, _ = application.NewEditSchedule(f.deps).Execute(marked, "alpha", id, application.ScheduleEdit{Prompt: strPtr("Check the inbox.")})
	}
	wg.Wait()
	assert.Empty(t, <-torn, "a read saw a prompt with the other state's flags")
}
