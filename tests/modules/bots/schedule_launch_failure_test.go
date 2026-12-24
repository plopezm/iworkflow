package bots_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/cronparser"
)

// failingRecord refuses to record the first run, as a busy database would.
type failingRecord struct {
	outbound.ScheduleRepository
	failures atomic.Int32
}

func (r *failingRecord) SaveExecution(ctx context.Context, execution models.Execution) error {
	if r.failures.CompareAndSwap(0, 1) {
		return errors.New("database is locked")
	}
	return r.ScheduleRepository.SaveExecution(ctx, execution)
}

// S5: a firing whose run cannot be recorded is not consumed; it is tried again.
func TestAFiringThatCannotBeRecordedIsTriedAgain(t *testing.T) {
	for name, when := range map[string]string{"one-shot": "en 10 minutos", "recurring": "0 */6 * * *"} {
		t.Run(name, func(t *testing.T) {
			f := newSchFixture(t, false)
			ctx := context.Background()
			schedule, err := f.create.Execute(ctx, "alpha", application.ScheduleInput{Name: name, Prompt: "work", When: when})
			require.NoError(t, err)
			repo := &failingRecord{ScheduleRepository: f.repo}
			f.scheduler = application.NewScheduler(application.SchedulerDeps{
				Schedules: repo, Bots: f.repo, Skills: f.deps.Skills, Runner: f.runner, Cron: cronparser.New(),
				Clock: f.clock, IDs: f.deps.IDs, MaxRunning: 4,
			})
			f.start()

			f.awaitTimer()
			f.clock.Advance(6 * time.Hour)
			waitFor(t, "the record fails", func() bool { return repo.failures.Load() == 1 })
			f.awaitTimer()
			stored, err := f.repo.GetSchedule(ctx, "alpha", schedule.ID())
			require.NoError(t, err)
			assert.False(t, stored.Completed(), "nothing ran, so the schedule is not completed")

			f.clock.Advance(time.Minute)
			assert.Equal(t, schedule.ID(), f.awaitStatus("alpha", schedule.ID(), models.ExecutionSucceeded).ScheduleID())
		})
	}
}
