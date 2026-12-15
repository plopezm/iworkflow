package application

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"iworkflow/internal/modules/summaries/domain/models"
)

// ErrJobRunning is returned when a generation is requested while another one is still running.
var ErrJobRunning = errors.New("a summary is already being generated")

// JobState is the stage of the generation job.
type JobState string

// States of the generation job.
const (
	JobIdle    JobState = "idle"
	JobRunning JobState = "running"
	JobDone    JobState = "done"
	JobFailed  JobState = "failed"
)

// JobSnapshot is a copy of the job state at one instant.
type JobSnapshot struct {
	State JobState
	Done  int
	Total int
	// Name is the file the finished job wrote.
	Name string
	// Error is the failure text of a failed job.
	Error string
}

// SummaryJobs runs one generation at a time in the background, since explaining each task takes minutes. It owns
// its goroutine: Shutdown cancels the job and waits for it.
type SummaryJobs struct {
	generate *GenerateSummary
	ctx      context.Context //nolint:containedctx // The job outlives the request that starts it, so it has its own owner context.
	cancel   context.CancelFunc
	wg       sync.WaitGroup

	mu   sync.Mutex
	snap JobSnapshot
}

// NewSummaryJobs builds the manager.
func NewSummaryJobs(generate *GenerateSummary) *SummaryJobs {
	ctx, cancel := context.WithCancel(context.Background())
	return &SummaryJobs{generate: generate, ctx: ctx, cancel: cancel, snap: JobSnapshot{State: JobIdle}}
}

// Start begins a generation, or returns ErrJobRunning.
func (j *SummaryJobs) Start(rng models.Range) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.snap.State == JobRunning {
		return ErrJobRunning
	}
	if j.ctx.Err() != nil {
		return fmt.Errorf("start summary job: %w", j.ctx.Err())
	}
	j.snap = JobSnapshot{State: JobRunning}
	j.wg.Add(1)
	go j.run(rng)
	return nil
}

func (j *SummaryJobs) run(rng models.Range) {
	defer j.wg.Done()
	result, err := j.generate.ExecuteWithProgress(j.ctx, rng, func(done int, total int) {
		j.mu.Lock()
		defer j.mu.Unlock()
		j.snap.Done, j.snap.Total = done, total
	})
	j.mu.Lock()
	defer j.mu.Unlock()
	if err != nil {
		j.snap.State, j.snap.Error = JobFailed, err.Error()
		return
	}
	j.snap.State, j.snap.Name = JobDone, result.Name
}

// Snapshot returns the current state of the job.
func (j *SummaryJobs) Snapshot() JobSnapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.snap
}

// Shutdown cancels the running job and waits for it to stop.
func (j *SummaryJobs) Shutdown() {
	j.cancel()
	j.wg.Wait()
}
