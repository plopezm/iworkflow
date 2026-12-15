package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// recordingHooks stands for the wrapped lifecycle hooks: it returns the report and error it was built with.
type recordingHooks struct {
	report tasksmodels.HookReport
	err    error
	calls  []tasksmodels.HookRequest
}

var _ tasksoutbound.LifecycleHooks = (*recordingHooks)(nil)

func (h *recordingHooks) Run(_ context.Context, req tasksmodels.HookRequest) (tasksmodels.HookReport, error) {
	h.calls = append(h.calls, req)
	return h.report, h.err
}

// fakeCapturer records the tasks it is asked to capture. When block is set, a capture waits for its context to end.
type fakeCapturer struct {
	mu        sync.Mutex
	taskIDs   []string
	err       error
	block     bool
	started   chan struct{}
	cancelled bool
}

func (f *fakeCapturer) CaptureKeyPoints(ctx context.Context, taskID string) error {
	f.mu.Lock()
	f.taskIDs = append(f.taskIDs, taskID)
	f.mu.Unlock()
	if f.block {
		f.started <- struct{}{}
		<-ctx.Done()
		f.mu.Lock()
		f.cancelled = true
		f.mu.Unlock()
		return ctx.Err()
	}
	return f.err
}

func (f *fakeCapturer) captured() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.taskIDs...)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
}

// The hooks delegate every request and return what the wrapped hooks returned; only the post hook of a finish
// starts a capture of the task.
func TestSummariesCaptureHooksReturnTheWrappedResultAndCaptureOnlyAFinish(t *testing.T) {
	t.Parallel()
	blocked := errors.New("a blocking hook failed")
	taskID := uuid.New()
	tests := map[string]struct {
		event       tasksmodels.HookEvent
		phase       tasksmodels.HookPhase
		hookErr     error
		wantCapture bool
	}{
		"start before":            {event: tasksmodels.HookEventStart, phase: tasksmodels.HookPhasePre},
		"start after":             {event: tasksmodels.HookEventStart, phase: tasksmodels.HookPhasePost},
		"finish before":           {event: tasksmodels.HookEventFinish, phase: tasksmodels.HookPhasePre},
		"finish before, blocked":  {event: tasksmodels.HookEventFinish, phase: tasksmodels.HookPhasePre, hookErr: blocked},
		"finish after":            {event: tasksmodels.HookEventFinish, phase: tasksmodels.HookPhasePost, wantCapture: true},
		"finish after, a failing": {event: tasksmodels.HookEventFinish, phase: tasksmodels.HookPhasePost, hookErr: blocked, wantCapture: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := tasksmodels.HookReport{Warnings: []string{"a warning"}}
			inner := &recordingHooks{report: want, err: tc.hookErr}
			var captured []string
			hooks := newSummariesCaptureHooks(inner, func(id string) { captured = append(captured, id) })
			req := tasksmodels.HookRequest{Event: tc.event, Phase: tc.phase, Task: tasksmodels.Task{ID: tasksmodels.TaskIDFromUUID(taskID)}}

			report, err := hooks.Run(context.Background(), req)

			assert.Equal(t, want, report)
			if tc.hookErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.hookErr)
			}
			assert.Equal(t, []tasksmodels.HookRequest{req}, inner.calls)
			if tc.wantCapture {
				assert.Equal(t, []string{taskID.String()}, captured)
			} else {
				assert.Empty(t, captured)
			}
		})
	}
}

// A failing capture is logged by the runner and never reaches the caller of the hooks.
func TestSummariesCaptureRunnerLogsAFailingCaptureWithoutFailingTheFinish(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	capturer := &fakeCapturer{err: errors.New("agent down")}
	runner := newSummariesCaptureRunner(capturer, slog.New(slog.NewTextHandler(&logs, nil)))
	inner := &recordingHooks{report: tasksmodels.HookReport{Warnings: []string{"kept"}}}
	hooks := newSummariesCaptureHooks(inner, runner.Start)

	report, err := hooks.Run(context.Background(), tasksmodels.HookRequest{
		Event: tasksmodels.HookEventFinish,
		Phase: tasksmodels.HookPhasePost,
		Task:  tasksmodels.Task{ID: tasksmodels.TaskIDFromUUID(uuid.New())},
	})
	require.Eventually(t, func() bool { return len(capturer.captured()) == 1 }, 5*time.Second, time.Millisecond)
	runner.Shutdown()

	require.NoError(t, err)
	assert.Equal(t, []string{"kept"}, report.Warnings)
	assert.Len(t, capturer.captured(), 1)
	assert.Contains(t, logs.String(), "agent down")
}

func TestSummariesCaptureRunnerCapturesInTheBackground(t *testing.T) {
	t.Parallel()
	capturer := &fakeCapturer{}
	runner := newSummariesCaptureRunner(capturer, discardLogger())

	runner.Start("task-one")
	runner.Start("task-two")
	// A capture that has not started when Shutdown begins is cancelled before it runs, so wait for both to start.
	require.Eventually(t, func() bool { return len(capturer.captured()) == 2 }, 5*time.Second, time.Millisecond)
	runner.Shutdown()

	assert.ElementsMatch(t, []string{"task-one", "task-two"}, capturer.captured())
}

// Shutdown cancels a capture in progress and waits for it to end; nothing starts afterwards.
func TestSummariesCaptureRunnerShutdownCancelsAndWaits(t *testing.T) {
	t.Parallel()
	capturer := &fakeCapturer{block: true, started: make(chan struct{}, 1)}
	runner := newSummariesCaptureRunner(capturer, discardLogger())
	runner.Start("task-one")
	select {
	case <-capturer.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the capture never started")
	}

	done := make(chan struct{})
	go func() {
		runner.Shutdown()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown did not return")
	}

	capturer.mu.Lock()
	cancelled := capturer.cancelled
	capturer.mu.Unlock()
	assert.True(t, cancelled, "Shutdown must cancel the capture before it returns")

	runner.Start("task-late")
	assert.Equal(t, []string{"task-one"}, capturer.captured(), "no capture starts after Shutdown")
}

// gatedCapturer runs each capture until the test releases it through gate, and counts the captures running at once.
type gatedCapturer struct {
	mu        sync.Mutex
	active    int
	maxActive int
	taskIDs   []string
	entered   chan string
	gate      chan struct{}
}

func newGatedCapturer() *gatedCapturer {
	return &gatedCapturer{entered: make(chan string, 100), gate: make(chan struct{})}
}

func (g *gatedCapturer) CaptureKeyPoints(ctx context.Context, taskID string) error {
	g.mu.Lock()
	g.active++
	g.maxActive = max(g.maxActive, g.active)
	g.taskIDs = append(g.taskIDs, taskID)
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.active--
		g.mu.Unlock()
	}()
	g.entered <- taskID
	select {
	case <-g.gate:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g *gatedCapturer) peak() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.maxActive
}

// awaitEntered waits until a capture has started, failing the test rather than hanging.
func awaitEntered(t *testing.T, g *gatedCapturer) string {
	t.Helper()
	select {
	case taskID := <-g.entered:
		return taskID
	case <-time.After(5 * time.Second):
		t.Fatal("a capture never started")
		return ""
	}
}

// release lets one running capture finish, failing the test rather than hanging.
func release(t *testing.T, g *gatedCapturer) {
	t.Helper()
	select {
	case g.gate <- struct{}{}:
	case <-time.After(5 * time.Second):
		t.Fatal("no capture was running to release")
	}
}

// Many finishes of different tasks never run more captures at once than the runner allows.
func TestSummariesCaptureRunnerNeverRunsMoreCapturesThanItsLimit(t *testing.T) {
	t.Parallel()
	const limit = 2
	const tasks = 10
	capturer := newGatedCapturer()
	runner := newSummariesCaptureRunnerWithLimit(capturer, discardLogger(), limit)
	for index := range tasks {
		runner.Start(fmt.Sprintf("task-%d", index))
	}
	for range limit {
		awaitEntered(t, capturer)
	}
	// The other tasks wait for a slot: no capture beyond the limit starts while the limit is busy.
	assert.Never(t, func() bool { return len(capturer.entered) > 0 }, 100*time.Millisecond, 5*time.Millisecond, "no capture starts beyond the limit")

	for range tasks {
		release(t, capturer)
	}
	runner.Shutdown()

	assert.Equal(t, limit, capturer.peak(), "the captures fill the limit and never exceed it")
	capturer.mu.Lock()
	captured := append([]string(nil), capturer.taskIDs...)
	capturer.mu.Unlock()
	assert.Len(t, captured, tasks, "every task is captured once")
}

// Repeated finishes of one task while its capture runs produce exactly one rerun, never a parallel run.
func TestSummariesCaptureRunnerCoalescesRepeatedFinishesOfOneTask(t *testing.T) {
	t.Parallel()
	capturer := newGatedCapturer()
	runner := newSummariesCaptureRunnerWithLimit(capturer, discardLogger(), 2)
	runner.Start("task-one")
	awaitEntered(t, capturer)

	runner.Start("task-one")
	runner.Start("task-one")
	runner.Start("task-one")
	release(t, capturer)
	assert.Equal(t, "task-one", awaitEntered(t, capturer), "the finishes that arrived meanwhile cause one rerun")
	release(t, capturer)
	runner.Shutdown()

	assert.Equal(t, 1, capturer.peak(), "one task is never captured twice at once")
	capturer.mu.Lock()
	captured := append([]string(nil), capturer.taskIDs...)
	capturer.mu.Unlock()
	assert.Equal(t, []string{"task-one", "task-one"}, captured)
}

// Shutdown cancels the captures waiting for a slot, so they never start and Shutdown returns.
func TestSummariesCaptureRunnerShutdownCancelsTheWaiters(t *testing.T) {
	t.Parallel()
	capturer := newGatedCapturer()
	runner := newSummariesCaptureRunnerWithLimit(capturer, discardLogger(), 1)
	runner.Start("task-one")
	awaitEntered(t, capturer)
	runner.Start("task-two")

	done := make(chan struct{})
	go func() {
		runner.Shutdown()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown hung on a capture waiting for a slot")
	}

	capturer.mu.Lock()
	captured := append([]string(nil), capturer.taskIDs...)
	capturer.mu.Unlock()
	assert.Equal(t, []string{"task-one"}, captured, "the waiting capture never starts")
}

// Once a capture ends the task is no longer pending: a later finish starts a new capture instead of being dropped as
// a duplicate of one that is long gone.
func TestSummariesCaptureRunnerCapturesAgainAfterTheTaskEnded(t *testing.T) {
	t.Parallel()
	capturer := newGatedCapturer()
	runner := newSummariesCaptureRunnerWithLimit(capturer, discardLogger(), 2)
	runner.Start("task-one")
	awaitEntered(t, capturer)
	release(t, capturer)
	require.Eventually(t, func() bool {
		runner.mu.Lock()
		defer runner.mu.Unlock()
		return len(runner.pending) == 0
	}, 5*time.Second, 5*time.Millisecond, "a finished capture leaves no pending entry")

	runner.Start("task-one")
	assert.Equal(t, "task-one", awaitEntered(t, capturer), "a finish after the end starts a new capture")
	release(t, capturer)
	runner.Shutdown()

	capturer.mu.Lock()
	captured := append([]string(nil), capturer.taskIDs...)
	capturer.mu.Unlock()
	assert.Equal(t, []string{"task-one", "task-one"}, captured)
}
