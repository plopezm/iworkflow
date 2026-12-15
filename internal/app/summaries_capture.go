package app

import (
	"context"
	"log/slog"
	"sync"

	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// summariesCapturer is the part of the summaries module the key points capture needs.
type summariesCapturer interface {
	CaptureKeyPoints(ctx context.Context, taskID string) error
}

// summariesCaptureRunner captures the key points of the finished tasks in the background: asking the agent takes
// minutes, and the finish of a task must not wait for it. It owns its goroutines: Shutdown cancels the captures in
// progress and waits for them.
type summariesCaptureRunner struct {
	capture summariesCapturer
	logger  *slog.Logger
	//nolint:containedctx // The captures outlive the finish request that starts them, so they have their own owner context.
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	// mu makes Start and Shutdown agree: no capture is added to wg once Shutdown has cancelled the context.
	mu sync.Mutex
}

func newSummariesCaptureRunner(capture summariesCapturer, logger *slog.Logger) *summariesCaptureRunner {
	ctx, cancel := context.WithCancel(context.Background())
	return &summariesCaptureRunner{capture: capture, logger: logger, ctx: ctx, cancel: cancel}
}

// Start captures the key points of the task in its own goroutine. After Shutdown it starts nothing.
func (r *summariesCaptureRunner) Start(taskID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return
	}
	r.wg.Add(1)
	go r.run(taskID)
}

// run captures one task. A failure is logged: the summary then explains the task with the agent, as before.
func (r *summariesCaptureRunner) run(taskID string) {
	defer r.wg.Done()
	if err := r.capture.CaptureKeyPoints(r.ctx, taskID); err != nil {
		r.logger.Warn("could not capture the key points of the task; its summary explains it with the agent", "task_id", taskID, "error", err)
	}
}

// Shutdown cancels the captures in progress and waits for them to end.
func (r *summariesCaptureRunner) Shutdown() {
	r.mu.Lock()
	r.cancel()
	r.mu.Unlock()
	r.wg.Wait()
}

// summariesCaptureHooks decorates the lifecycle hooks of the tasks. It runs the wrapped hooks and returns their
// result unchanged; once a finish has succeeded (its post phase) it starts the capture of the task. The capture never
// affects the finish, so it is started without waiting for it.
type summariesCaptureHooks struct {
	next    tasksoutbound.LifecycleHooks
	capture func(taskID string)
}

var _ tasksoutbound.LifecycleHooks = (*summariesCaptureHooks)(nil)

func newSummariesCaptureHooks(next tasksoutbound.LifecycleHooks, capture func(taskID string)) *summariesCaptureHooks {
	return &summariesCaptureHooks{next: next, capture: capture}
}

// Run delegates the request to the wrapped hooks and returns what they return.
func (h *summariesCaptureHooks) Run(ctx context.Context, req tasksmodels.HookRequest) (tasksmodels.HookReport, error) {
	report, err := h.next.Run(ctx, req)
	if req.Event == tasksmodels.HookEventFinish && req.Phase == tasksmodels.HookPhasePost {
		h.capture(req.Task.ID.String())
	}
	return report, err //nolint:wrapcheck // The hooks' error passes through unchanged: the tasks module maps it to the blocking error.
}
