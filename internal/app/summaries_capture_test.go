package app

import (
	"bytes"
	"context"
	"errors"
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
