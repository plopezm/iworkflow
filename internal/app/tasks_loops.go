package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	agentsettingsbackground "iworkflow/internal/modules/agent_settings/infrastructure/background"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/infrastructure/background"
)

// shutdownStepTimeout is the budget of each shutdown step, 30s as in the Rust main (SHUTDOWN_FLUSH_TIMEOUT): it must
// outlast the stop of an agent (15s graceful plus the forced kill). The steps do not share one deadline: a slow step must not
// leave the next one, such as the agent event flush, without time to persist.
const (
	shutdownStepTimeout = 30 * time.Second
	// shutdownSlack is added to the sum of the step budgets to form the global shutdown bound.
	shutdownSlack = 5 * time.Second
)

// taskLoops are the background loops of the tasks module: the dependency graph, the usage-limit resume, the prune of old merged tasks and the retry of the pending node results. They run
// in goroutines the application owns, on a context that outlives the HTTP server's drain, and Shutdown cancels them
// and waits for every one.
type taskLoops struct {
	// graphTick and resumeTick are the intervals of the loops. They default to the Rust ones.
	graphTick  time.Duration
	resumeTick time.Duration
	// pruneTick is the interval of the prune of the old merged tasks.
	pruneTick time.Duration
	// resultSyncTick is the interval of the retry of the pending node results.
	resultSyncTick time.Duration
	// modelsTick is the interval of the refresh of the stored model lists.
	modelsTick time.Duration
	// graphSweeps and resumeSweeps count the sweeps the loops started. The tests read them to see that the loops run.
	graphSweeps      atomic.Int64
	resumeSweeps     atomic.Int64
	pruneSweeps      atomic.Int64
	resultSyncSweeps atomic.Int64
	// cancel stops the loops; nil until Start runs.
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// newTaskLoops returns the loops with the intervals of the Rust version.
func newTaskLoops() *taskLoops {
	return &taskLoops{graphTick: background.GraphTick, resumeTick: background.ResumeTick, pruneTick: background.PruneTick, resultSyncTick: background.ResultSyncTick, modelsTick: agentsettingsbackground.RefreshTick}
}

// countedSuccessors counts the sweeps of the graph loop before it runs the trigger.
type countedSuccessors struct {
	inner  inbound.SuccessorTrigger
	sweeps *atomic.Int64
}

// Trigger counts the sweep and starts the successors of the graph. Errors pass through unchanged: the loop only logs them.
func (c countedSuccessors) Trigger(ctx context.Context) (int, error) {
	c.sweeps.Add(1)
	return c.inner.Trigger(ctx) //nolint:wrapcheck // The loop logs the error as it is; it is not user-visible text.
}

// countedResumer counts the sweeps of the resume loop before it runs the resumer.
type countedResumer struct {
	inner  inbound.RateLimitedResumer
	sweeps *atomic.Int64
}

// Execute counts the sweep and resumes the due tasks. Errors pass through unchanged: the loop classifies them.
func (c countedResumer) Execute(ctx context.Context, now time.Time) (int, error) {
	c.sweeps.Add(1)
	return c.inner.Execute(ctx, now) //nolint:wrapcheck // The loop classifies the error by its kind; wrapping is not needed.
}

// countedResultSync counts the sweeps of the result sync loop before it runs the syncer.
type countedResultSync struct {
	inner  inbound.PendingResultSyncer
	sweeps *atomic.Int64
}

// Execute counts the sweep and retries the pending results. Errors pass through unchanged: the loop logs them.
func (c countedResultSync) Execute(ctx context.Context) (int, error) {
	c.sweeps.Add(1)
	return c.inner.Execute(ctx) //nolint:wrapcheck // The loop logs the error as it is; the node's refusal text is the one the user sees.
}

// countedPruner counts the sweeps of the prune loop before it runs the pruner.
type countedPruner struct {
	inner  inbound.MergedTasksPruner
	sweeps *atomic.Int64
}

// Execute counts the sweep and prunes. Errors pass through unchanged: the loop only logs them.
func (c countedPruner) Execute(ctx context.Context, now time.Time) (int, error) {
	c.sweeps.Add(1)
	return c.inner.Execute(ctx, now) //nolint:wrapcheck // The loop logs the error as it is; it is not user-visible text.
}

// Start runs the startup steps of the tasks module and then starts its background loops. It runs before the server
// listens, as the Rust main does: the tasks a restart interrupted are marked first, and then the worktrees that no
// open task owns are swept. A failed task reconciliation stops the start-up; a failed hook run reconciliation or sweep is only logged.
func (a *App) Start(ctx context.Context) error {
	if a.loops.cancel != nil {
		return errors.New("the tasks background loops are already running")
	}
	interrupted, err := a.tasks.Reconcile.Execute(ctx)
	if err != nil {
		return fmt.Errorf("reconcile tasks: %w", err)
	}
	if interrupted > 0 {
		a.logger.Info("tasks marked as interrupted after the restart", "count", interrupted)
	}
	// No btw fork survives a restart: the questions a dead process left streaming are failed before any is asked.
	// A failure here is only logged, as the hook runs are: the questions are a list, not a blocker of the start.
	failedQuestions, err := a.tasks.Btw.ReconcileInterrupted(ctx)
	switch {
	case err != nil:
		a.logger.Warn("cannot reconcile the btw questions left streaming by the last process", "error", err)
	case failedQuestions > 0:
		a.logger.Info("btw questions left streaming by the last process marked as failed", "count", failedQuestions)
	}
	// A hook run still marked running belongs to a process that died: no hook of this process can be alive before the
	// server starts serving, so those runs are closed here, next to the tasks they belong to.
	// A failure here is only logged: the records are cosmetic for the status strip and must not keep the server down.
	closedRuns, err := a.taskHooks.ReconcileHookRuns.Execute(ctx)
	switch {
	case err != nil:
		a.logger.Warn("cannot reconcile the hook runs left running by the last process", "error", err)
	case closedRuns > 0:
		a.logger.Info("hook runs left running by the last process marked as failed", "count", closedRuns)
	}
	removed, err := a.tasks.SweepWorktrees.Execute(ctx)
	switch {
	case err != nil:
		a.logger.Warn("cannot sweep the orphan worktrees", "error", err)
	case removed > 0:
		a.logger.Info("orphan worktree folders deleted", "count", removed)
	}
	a.startLoops(ctx)
	return nil
}

// startLoops runs every background loop in a goroutine the application owns. The loops are listed once, and the wait group
// is sized from that list, so adding a loop cannot leave the wait short. Their context is detached from the start-up
// context, so the loops keep running while the HTTP server drains; Shutdown cancels them afterwards.
func (a *App) startLoops(ctx context.Context) {
	loopCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	a.loops.cancel = cancel
	loops := []func(context.Context){
		a.runGraphLoop,
		a.runResumeLoop,
		a.runPruneLoop,
		a.runResultSyncLoop,
		a.runNodeEventsLoop,
		a.runEngramStart,
		a.runRuntimeWarmup,
		a.runModelsRefreshLoop,
		a.runBots,
	}
	a.loops.wg.Add(len(loops))
	for _, loop := range loops {
		go loop(loopCtx)
	}
}

// runBots drives the bot schedules until ctx ends. The module cancels the runs it started and returns once they have all
// returned, so Shutdown, which cancels ctx and waits for the loops, also waits for them.
func (a *App) runBots(ctx context.Context) {
	defer a.loops.wg.Done()
	if err := a.bots.Run(ctx); err != nil {
		a.logger.Error("the bot schedules stopped with an error", "error", err)
	}
}

// runModelsRefreshLoop keeps the stored model lists current until ctx ends. It is the only code that lists the
// models of the agents: the screens read what it stored, so a slow agent never delays a page.
func (a *App) runModelsRefreshLoop(ctx context.Context) {
	defer a.loops.wg.Done()
	if a.refreshModels == nil {
		return
	}
	if err := agentsettingsbackground.RunRefreshLoop(ctx, a.refreshModels, a.loops.modelsTick); err != nil {
		a.logger.Error("the model catalog refresh loop stopped with an error", "error", err)
	}
}

// runRuntimeWarmup fills the installed-runtime cache once, so the first registration or edit screen does not wait
// for the login-shell probes. It returns when the probes finish or ctx ends; a probe still running when ctx ends
// finishes on its own, bounded by its timeout, so shutdown never waits for it.
func (a *App) runRuntimeWarmup(ctx context.Context) {
	defer a.loops.wg.Done()
	if a.warmRuntimes != nil {
		a.warmRuntimes(ctx)
	}
}

// runGraphLoop evaluates the dependency graph until ctx ends. The error is only returned for an invalid interval.
func (a *App) runGraphLoop(ctx context.Context) {
	defer a.loops.wg.Done()
	trigger := countedSuccessors{inner: a.tasks.Successors, sweeps: &a.loops.graphSweeps}
	if err := background.RunGraphLoop(ctx, trigger, a.loops.graphTick); err != nil {
		a.logger.Error("the dependency graph loop stopped with an error", "error", err)
	}
}

// runPruneLoop deletes the old merged tasks until ctx ends, on the wall clock.
func (a *App) runPruneLoop(ctx context.Context) {
	defer a.loops.wg.Done()
	pruner := countedPruner{inner: a.tasks.PruneMerged, sweeps: &a.loops.pruneSweeps}
	clock := func() time.Time { return time.Now().UTC() }
	if err := background.RunPruneLoop(ctx, pruner, clock, a.loops.pruneTick); err != nil {
		a.logger.Error("the merged tasks prune loop stopped with an error", "error", err)
	}
}

// runResultSyncLoop retries the pending node results until ctx ends. The error is only returned for an invalid interval.
func (a *App) runResultSyncLoop(ctx context.Context) {
	defer a.loops.wg.Done()
	syncer := countedResultSync{inner: a.tasks.PendingResultSync, sweeps: &a.loops.resultSyncSweeps}
	if err := background.RunResultSyncLoop(ctx, syncer, a.loops.resultSyncTick); err != nil {
		a.logger.Error("the node result sync loop stopped with an error", "error", err)
	}
}

// runNodeEventsLoop follows the agent event streams of the enabled nodes until ctx ends. The error is only returned for an
// invalid interval, and a module without node streams returns at once.
func (a *App) runNodeEventsLoop(ctx context.Context) {
	defer a.loops.wg.Done()
	if err := background.RunNodeEvents(ctx, a.tasks.NodeEvents); err != nil {
		a.logger.Error("the node agent events loop stopped with an error", "error", err)
	}
}

// runResumeLoop resumes the rate-limited tasks until ctx ends, on the wall clock.
func (a *App) runResumeLoop(ctx context.Context) {
	defer a.loops.wg.Done()
	resumer := countedResumer{inner: a.tasks.ResumeRateLimited, sweeps: &a.loops.resumeSweeps}
	clock := func() time.Time { return time.Now().UTC() }
	if err := background.RunResumeLoop(ctx, resumer, clock, a.loops.resumeTick); err != nil {
		a.logger.Error("the usage-limit resume loop stopped with an error", "error", err)
	}
}

// stopLoops cancels the background loops and waits for every one of them to return. Before Start it does nothing. The wait is bounded by the
// shutdown step that runs it.
func (a *App) stopLoops(context.Context) error {
	if a.loops.cancel == nil {
		return nil
	}
	a.loops.cancel()
	a.loops.wg.Wait()
	return nil
}

// shutdownStep is one step of Shutdown. Its name is the one the error of a step that runs out of time reports.
type shutdownStep struct {
	name string
	run  func(ctx context.Context) error
}

// runShutdownSteps runs the steps in order, each bounded by boundedStep, and returns their errors joined.
func runShutdownSteps(ctx context.Context, timeout time.Duration, steps []shutdownStep) error {
	errs := make([]error, 0, len(steps))
	for _, step := range steps {
		errs = append(errs, boundedStep(ctx, step.name, timeout, step.run))
	}
	return errors.Join(errs...)
}

// boundedStep runs step with a budget of its own: a context that keeps the values of ctx but not its deadline, expiring
// after timeout. It waits for the step until the step finishes, its budget ends, or ctx ends. ctx is the global upper
// bound of the whole shutdown, so an explicit cancel or an expired deadline of the caller stops the wait too. A step
// still running then is abandoned: its goroutine ends when the step returns, and the caller moves on.
//
// The result is nil only when the step has returned. A step that finished at the same moment the wait ends counts as
// finished, so a result never reports an unfinished step as done.
func boundedStep(ctx context.Context, name string, timeout time.Duration, step func(context.Context) error) error {
	stepCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	finished := make(chan error, 1)
	// The budget is released only once the step returns, so an abandoned step keeps running on a live context.
	go func() {
		defer cancel()
		finished <- step(stepCtx)
	}()
	select {
	case err := <-finished:
		return stepResult(name, err)
	case <-stepCtx.Done():
	case <-ctx.Done():
	}
	select {
	case err := <-finished:
		return stepResult(name, err)
	default:
	}
	reason := ctx.Err()
	if reason == nil {
		reason = stepCtx.Err()
	}
	return fmt.Errorf("%s did not finish before its deadline: %w", name, reason)
}

// stepResult names the error of a step that returned one.
func stepResult(name string, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// runEngramStart makes sure Engram runs: it starts it only when nothing answers at the configured address and the
// address allows it. The goroutine is owned by the loops, so Shutdown cancels the wait and joins it. The Engram process
// itself is detached on purpose and outlives iworkflow.
func (a *App) runEngramStart(ctx context.Context) {
	defer a.loops.wg.Done()
	settings, outcome, err := a.engram.Apply.Execute(ctx)
	switch {
	case ctx.Err() != nil:
		return
	case err != nil:
		a.logger.Warn("engram is not available", "error", err)
	case outcome == "started":
		a.logger.Info("engram started", "address", settings.URL)
	}
}
