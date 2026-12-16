package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/application"
)

// blockingPoints is a key point store whose reads wait until released, so a generation stays running.
type blockingPoints struct {
	release chan struct{}
	started chan struct{}
}

func (b *blockingPoints) Get(ctx context.Context, _ string) (string, bool, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	select {
	case <-b.release:
		return "explained", true, nil
	case <-ctx.Done():
		return "", false, ctx.Err()
	}
}

func (b *blockingPoints) Save(context.Context, string, string, time.Time) error { return nil }

func (b *blockingPoints) Delete(context.Context, string) error { return nil }

func newJobs(points *blockingPoints, store *fakeStore) *application.SummaryJobs {
	generate := application.NewGenerateSummary(sampleSource(), &fakeLinks{}, &fakeSettings{enabled: true}, store, points)
	return application.NewSummaryJobs(generate)
}

func TestSummaryJobsRunsInTheBackgroundAndReportsProgress(t *testing.T) {
	points := &blockingPoints{release: make(chan struct{}), started: make(chan struct{}, 1)}
	store := &fakeStore{}
	jobs := newJobs(points, store)
	t.Cleanup(jobs.Shutdown)

	require.NoError(t, jobs.Start(newRange(t, "2026-12-01", "2026-12-07")))
	<-points.started

	running := jobs.Snapshot()
	assert.Equal(t, application.JobRunning, running.State)
	assert.Equal(t, 2, running.Total)
	assert.Equal(t, 0, running.Done)

	close(points.release)
	require.Eventually(t, func() bool { return jobs.Snapshot().State == application.JobDone }, 2*time.Second, 5*time.Millisecond)
	finished := jobs.Snapshot()
	assert.Equal(t, 2, finished.Done)
	assert.Equal(t, "summary-2026-12-01_2026-12-07.md", finished.Name)
	assert.Contains(t, store.files, finished.Name)
}

func TestSummaryJobsAllowsOneJobAtATime(t *testing.T) {
	points := &blockingPoints{release: make(chan struct{}), started: make(chan struct{}, 1)}
	jobs := newJobs(points, &fakeStore{})
	t.Cleanup(jobs.Shutdown)
	rng := newRange(t, "2026-12-01", "2026-12-07")

	require.NoError(t, jobs.Start(rng))
	<-points.started

	require.ErrorIs(t, jobs.Start(rng), application.ErrJobRunning)
	close(points.release)
}

func TestSummaryJobsReportsAFailureAndAllowsANewJob(t *testing.T) {
	points := &blockingPoints{release: make(chan struct{}), started: make(chan struct{}, 1)}
	close(points.release)
	jobs := newJobs(points, &fakeStore{err: context.DeadlineExceeded})
	t.Cleanup(jobs.Shutdown)
	rng := newRange(t, "2026-12-01", "2026-12-07")

	require.NoError(t, jobs.Start(rng))
	require.Eventually(t, func() bool { return jobs.Snapshot().State == application.JobFailed }, 2*time.Second, 5*time.Millisecond)
	assert.NotEmpty(t, jobs.Snapshot().Error)

	require.NoError(t, jobs.Start(rng), "a failed job does not block the next one")
}

func TestSummaryJobsShutdownCancelsTheRunningJob(t *testing.T) {
	points := &blockingPoints{release: make(chan struct{}), started: make(chan struct{}, 1)}
	jobs := newJobs(points, &fakeStore{})
	require.NoError(t, jobs.Start(newRange(t, "2026-12-01", "2026-12-07")))
	<-points.started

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
	jobs := newJobs(&blockingPoints{}, &fakeStore{})

	assert.Equal(t, application.JobIdle, jobs.Snapshot().State)
}
