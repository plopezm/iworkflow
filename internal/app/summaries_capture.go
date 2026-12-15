package app

import (
	"context"
	"log/slog"
	"sync"

	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksoutbound "iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// summariesCaptureConcurrency is how many key points captures run at once; the others wait for a slot.
const summariesCaptureConcurrency = 2

// summariesCapturer is the part of the summaries module the key points capture needs.
type summariesCapturer interface {
	CaptureKeyPoints(ctx context.Context, taskID string) error
}

// summariesCaptureRunner captures the key points of the finished tasks in the background: asking the agent takes
// minutes, and the finish of a task must not wait for it. It owns its goroutines: Shutdown cancels the captures in
// progress and waits for them. At most summariesCaptureConcurrency captures run at once, and a task has at most one
// capture in flight: a finish that arrives while one is pending marks it for exactly one rerun.
type summariesCaptureRunner struct {
	capture summariesCapturer
	logger  *slog.Logger
	//nolint:containedctx // The captures outlive the finish request that starts them, so they have their own owner context.
	ctx    context.Context
	cancel context.CancelFunc
	// slots bounds the captures running at once: a capture holds one while it runs.
	slots chan struct{}
	wg    sync.WaitGroup
	// mu guards pending and makes Start and Shutdown agree: no capture is added to wg once Shutdown has cancelled the
	// context.
	mu sync.Mutex
	// pending holds the tasks with a capture running or waiting for a slot. The value is true when another finish
	// arrived meanwhile, so the capture runs once more after the current one.
	pending map[string]bool
}

func newSummariesCaptureRunner(capture summariesCapturer, logger *slog.Logger) *summariesCaptureRunner {
	return newSummariesCaptureRunnerWithLimit(capture, logger, summariesCaptureConcurrency)
}

// newSummariesCaptureRunnerWithLimit builds a runner that runs at most limit captures at once (at least one).
func newSummariesCaptureRunnerWithLimit(capture summariesCapturer, logger *slog.Logger, limit int) *summariesCaptureRunner {
	ctx, cancel := context.WithCancel(context.Background())
	if limit < 1 {
		limit = 1
	}
	return &summariesCaptureRunner{
		capture: capture,
		logger:  logger,
		ctx:     ctx,
		cancel:  cancel,
		slots:   make(chan struct{}, limit),
		pending: map[string]bool{},
	}
}

// Start captures the key points of the task in the background. A task already pending is not captured again in
// parallel: the pending capture runs once more after the current one. After Shutdown it starts nothing.
func (r *summariesCaptureRunner) Start(taskID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return
	}
	if _, pending := r.pending[taskID]; pending {
		r.pending[taskID] = true
		return
	}
	r.pending[taskID] = false
	r.wg.Add(1)
	go r.run(taskID)
}

// run captures one task, waiting for a slot first, and repeats while a finish arrived during the capture. A failure
// is logged: the summary then explains the task with the agent, as before.
func (r *summariesCaptureRunner) run(taskID string) {
	defer r.wg.Done()
	for {
		if !r.acquireSlot() {
			r.forget(taskID)
			return
		}
		err := r.capture.CaptureKeyPoints(r.ctx, taskID)
		<-r.slots
		if err != nil {
			r.logger.Warn("could not capture the key points of the task; its summary explains it with the agent", "task_id", taskID, "error", err)
		}
		if !r.takeRerun(taskID) {
			return
		}
	}
}

// acquireSlot waits for a free slot. It returns false when the runner is shut down first; the slot it takes is then
// given back.
func (r *summariesCaptureRunner) acquireSlot() bool {
	select {
	case r.slots <- struct{}{}:
	case <-r.ctx.Done():
		return false
	}
	if r.ctx.Err() != nil {
		<-r.slots
		return false
	}
	return true
}

// takeRerun reports whether a finish arrived while the capture ran, and clears the mark so only one rerun happens.
// When there is no rerun the task is forgotten, so a later finish starts a new capture.
func (r *summariesCaptureRunner) takeRerun(taskID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pending[taskID] && r.ctx.Err() == nil {
		r.pending[taskID] = false
		return true
	}
	delete(r.pending, taskID)
	return false
}

// forget drops the task from the pending captures.
func (r *summariesCaptureRunner) forget(taskID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.pending, taskID)
}

// Shutdown cancels the captures in progress and the ones waiting for a slot, and waits for them to end.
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
