package bots_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/cronparser"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// waitingSchedules is the schedule store of the shutdown test: once blocking is set, a list waits for its context to end, as a
// read that shutdown cuts short does.
type waitingSchedules struct {
	outbound.ScheduleRepository
	blocking chan struct{}
	read     chan struct{}
}

// ListSchedules returns the stored list, or, once blocking is closed, waits for ctx and returns its error.
func (s waitingSchedules) ListSchedules(ctx context.Context, botID string) ([]models.Schedule, error) {
	select {
	case <-s.blocking:
		select {
		case s.read <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	default:
		return s.ScheduleRepository.ListSchedules(ctx, botID)
	}
}

// A shutdown that cuts a refresh of the schedules short is a shutdown, not a failure: Run returns nil, as it does when nothing
// was in progress. The refresh is what a deletion wakes the scheduler for, so the two are close in time.
func TestSchedulerShutdownDuringARefreshIsNotAFailure(t *testing.T) {
	db := dbtest.New(t)
	repo := persistence.NewRepository(db)
	ctx := context.Background()
	provider, err := models.NewProvider("p1", "Provider", models.KindOpenAI, models.CredentialAPIKey, "https://api.example.com/v1", "sk-test")
	require.NoError(t, err)
	require.NoError(t, repo.SaveProvider(ctx, provider))
	bot, err := models.NewBot("alpha", models.BotSpec{Name: "alpha", Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: "/work/alpha"})
	require.NoError(t, err)
	require.NoError(t, repo.SaveBot(ctx, bot))
	clock := newSchClock(schNow(t))
	schedules := waitingSchedules{ScheduleRepository: repo, blocking: make(chan struct{}), read: make(chan struct{}, 1)}
	scheduler := application.NewScheduler(application.SchedulerDeps{
		Schedules: schedules, Bots: repo, Skills: schSkills{}, Runner: newSchRunner("done"), Cron: cronparser.New(),
		Clock: clock, IDs: &schIDs{},
	})
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- scheduler.Run(runCtx) }()
	waitFor(t, "the scheduler runs", scheduler.Running)

	// The next refresh, woken by a deletion, is the one shutdown cuts short.
	close(schedules.blocking)
	scheduler.Wake()
	select {
	case <-schedules.read:
	case <-time.After(5 * time.Second):
		require.FailNow(t, "the scheduler never read the schedules after the wake")
	}
	stop()

	assert.NoError(t, <-done, "a read cut short by shutdown is not reported as a failure of the scheduler")
}
