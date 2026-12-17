package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/application"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

// blockingAgent is an agent whose runs wait until released, so a generation stays running.
type blockingAgent struct {
	release chan struct{}
	started chan struct{}
}

func (b *blockingAgent) Run(ctx context.Context, _ string, _ string, _ outbound.AgentChoice) (string, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	select {
	case <-b.release:
		return "REQUEST: asked\nSOLUTION: done", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func newJobs(agent *blockingAgent, store *fakeStore) *application.SummaryJobs {
	generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, &fakeSettings{enabled: true}, &fakeReplies{}, agent, store)
	return application.NewSummaryJobs(generate)
}

func TestSummaryJobsRunsInTheBackgroundAndReportsProgress(t *testing.T) {
	agent := &blockingAgent{release: make(chan struct{}), started: make(chan struct{}, 1)}
	store := &fakeStore{}
	jobs := newJobs(agent, store)
	t.Cleanup(jobs.Shutdown)

	require.NoError(t, jobs.Start(newRange(t, "2026-12-01", "2026-12-07")))
	<-agent.started

	running := jobs.Snapshot()
	assert.Equal(t, application.JobRunning, running.State)
	assert.Equal(t, 2, running.Total)
	assert.Equal(t, 0, running.Done)

	close(agent.release)
	require.Eventually(t, func() bool { return jobs.Snapshot().State == application.JobDone }, 2*time.Second, 5*time.Millisecond)
	finished := jobs.Snapshot()
	assert.Equal(t, 2, finished.Done)
	assert.Equal(t, "summary-2026-12-01_2026-12-07.md", finished.Name)
	assert.Contains(t, store.files, finished.Name)
}

func TestSummaryJobsAllowsOneJobAtATime(t *testing.T) {
	agent := &blockingAgent{release: make(chan struct{}), started: make(chan struct{}, 1)}
	jobs := newJobs(agent, &fakeStore{})
	t.Cleanup(jobs.Shutdown)
	rng := newRange(t, "2026-12-01", "2026-12-07")

	require.NoError(t, jobs.Start(rng))
	<-agent.started

	require.ErrorIs(t, jobs.Start(rng), application.ErrJobRunning)
	close(agent.release)
}

func TestSummaryJobsReportsAFailureAndAllowsANewJob(t *testing.T) {
	agent := &blockingAgent{release: make(chan struct{}), started: make(chan struct{}, 1)}
	close(agent.release)
	jobs := newJobs(agent, &fakeStore{err: context.DeadlineExceeded})
	t.Cleanup(jobs.Shutdown)
	rng := newRange(t, "2026-12-01", "2026-12-07")

	require.NoError(t, jobs.Start(rng))
	require.Eventually(t, func() bool { return jobs.Snapshot().State == application.JobFailed }, 2*time.Second, 5*time.Millisecond)
	assert.NotEmpty(t, jobs.Snapshot().Error)

	require.NoError(t, jobs.Start(rng), "a failed job does not block the next one")
}

func TestSummaryJobsShutdownCancelsTheRunningJob(t *testing.T) {
	agent := &blockingAgent{release: make(chan struct{}), started: make(chan struct{}, 1)}
	jobs := newJobs(agent, &fakeStore{})
	require.NoError(t, jobs.Start(newRange(t, "2026-12-01", "2026-12-07")))
	<-agent.started

	done := make(chan struct{})
	go func() {
		jobs.Shutdown()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Shutdown did not wait for the job to stop")
	}
	assert.NotEqual(t, application.JobRunning, jobs.Snapshot().State)
}

func TestSummaryJobsStartsIdle(t *testing.T) {
	jobs := newJobs(&blockingAgent{}, &fakeStore{})

	assert.Equal(t, application.JobIdle, jobs.Snapshot().State)
}
