package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

const (
	// localSearchPoll is how often the demand is read. Bots change from several screens and tools, so it is polled. While an
	// install or a start runs, the demand is read on the same schedule and the step is cancelled when it ends.
	localSearchPoll = 5 * time.Second
	// localSearchRetry is the pause after a failed installation or start, and after the instance exits by itself.
	localSearchRetry = 10 * time.Minute
)

// errLocalSearchExited is the failure of an instance that exited by itself. Its server log is in the managed folder.
var errLocalSearchExited = errors.New("the instance exited unexpectedly")

// LocalSearchDeps are the dependencies of the managed search instance. A nil Engine turns it off.
type LocalSearchDeps struct {
	Engine   outbound.LocalSearchEngine
	Bots     outbound.BotRepository
	Settings outbound.WebSettingsStore
	Consent  outbound.SearchConsentStore
	Clock    outbound.ScheduleClock
	// Log receives the failures and the unexpected exits, once each. Nil logs nothing.
	Log outbound.LocalSearchLog
}

// LocalSearch keeps the managed search instance running while it is needed: the user said yes, some bot that is not paused
// has the web toolset, and no search provider is saved.
type LocalSearch struct {
	deps LocalSearchDeps

	mu     sync.Mutex
	status outbound.LocalSearchStatus
	// acks are the nudges waiting for the supervisor to read the answer; resetRetry is set by a nudge, which ends the pause
	// after a failure. Both are guarded by mu.
	acks       []chan struct{}
	resetRetry bool

	// wake ends the wait of Run and stepWake ends the watch of a running install or start: a nudge sends to both, so
	// neither misses it.
	wake     chan struct{}
	stepWake chan struct{}

	// process and retryAt belong to Run.
	process outbound.LocalSearchProcess
	retryAt time.Time
}

var _ outbound.LocalSearchState = (*LocalSearch)(nil)

// NewLocalSearch builds the supervisor. It does nothing until Run.
func NewLocalSearch(deps LocalSearchDeps) *LocalSearch {
	phase := outbound.LocalSearchOff
	if deps.Engine == nil {
		phase = outbound.LocalSearchDisabled
	}
	return &LocalSearch{
		deps: deps, status: outbound.LocalSearchStatus{Phase: phase},
		wake: make(chan struct{}, 1), stepWake: make(chan struct{}, 1),
	}
}

// Status returns where the instance stands.
func (s *LocalSearch) Status() outbound.LocalSearchStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *LocalSearch) set(status outbound.LocalSearchStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

// Run starts and stops the instance as the demand changes, until ctx ends; the instance is stopped before it returns.
func (s *LocalSearch) Run(ctx context.Context) error {
	if s.deps.Engine == nil {
		return nil
	}
	defer s.halt(outbound.LocalSearchOff)
	for ctx.Err() == nil {
		s.reconcile(ctx)
		var exited <-chan struct{}
		if s.process != nil {
			exited = s.process.Done()
		}
		select {
		case <-ctx.Done():
		case <-s.wake:
		case <-exited:
			logged := exitError(s.process)
			s.process.Stop()
			s.process = nil
			s.logExited(logged)
			s.failed(errLocalSearchExited)
		case <-s.deps.Clock.After(localSearchPoll):
		}
	}
	return nil
}

// Apply asks the supervisor to read the answer now, and returns a channel closed once it has read it, so the phase it
// reports then follows the answer. A nudge also ends the pause after a failure: a change the user makes is tried at once.
// Without an engine there is nothing to read, and the channel is closed at once.
func (s *LocalSearch) Apply() <-chan struct{} {
	done := make(chan struct{})
	if s.deps.Engine == nil {
		close(done)
		return done
	}
	s.mu.Lock()
	s.acks = append(s.acks, done)
	s.resetRetry = true
	s.mu.Unlock()
	signal(s.wake)
	signal(s.stepWake)
	return done
}

// signal sends without blocking: one pending signal is enough, as the receiver reads the state anyway.
func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// takeNudges returns the nudges waiting for a read, and whether one of them ends the retry pause.
func (s *LocalSearch) takeNudges() (acks []chan struct{}, reset bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acks, reset = s.acks, s.resetRetry
	s.acks, s.resetRetry = nil, false
	return acks, reset
}

// reconcile brings the instance in line with the demand. Installing and starting block it; the demand is read while they run.
// The nudges taken here are answered once the phase follows the demand: before a blocking step, or on return.
func (s *LocalSearch) reconcile(ctx context.Context) {
	acks, reset := s.takeNudges()
	answered := false
	answer := func() {
		if !answered {
			answered = true
			for _, ack := range acks {
				close(ack)
			}
		}
	}
	defer answer()
	if reset {
		s.retryAt = time.Time{}
	}
	demand, err := s.demand(ctx)
	if err != nil {
		// The demand is unknown: leave things as they are and read it again on the next poll.
		return
	}
	if !demand.wanted() {
		s.halt(demand.idle())
		return
	}
	if s.process != nil || s.deps.Clock.Now().Before(s.retryAt) {
		return
	}
	s.set(outbound.LocalSearchStatus{Phase: outbound.LocalSearchInstalling})
	answer()
	ended, err := s.step(ctx, s.deps.Engine.Install)
	if ctx.Err() != nil {
		return
	}
	if ended || s.unwanted(ctx) {
		s.endIdle(ctx)
		return
	}
	if err != nil {
		s.fail(err)
		return
	}
	s.set(outbound.LocalSearchStatus{Phase: outbound.LocalSearchStarting})
	var process outbound.LocalSearchProcess
	ended, err = s.step(ctx, func(ctx context.Context) error {
		started, startErr := s.deps.Engine.Start(ctx)
		process = started
		if startErr != nil {
			return fmt.Errorf("start the managed SearXNG: %w", startErr)
		}
		return nil
	})
	if ctx.Err() != nil || ended || s.unwanted(ctx) {
		// Starting may have succeeded meanwhile: such an instance is stopped here, as nothing else owns it yet.
		if process != nil {
			process.Stop()
		}
		if ctx.Err() == nil {
			s.endIdle(ctx)
		}
		return
	}
	if err != nil {
		s.fail(err)
		return
	}
	s.process = process
	s.set(outbound.LocalSearchStatus{Phase: outbound.LocalSearchRunning, URL: process.URL()})
}

// step runs one long step of the instance: an install or a start. While it runs, the demand is read on every poll, and the
// step is cancelled when the demand ends; ended reports that. step returns only after its watcher has ended, so no goroutine
// is left behind.
func (s *LocalSearch) step(ctx context.Context, run func(context.Context) error) (ended bool, err error) {
	stepCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	watched := make(chan struct{})
	gone := false
	go func() {
		defer close(watched)
		for {
			select {
			case <-stepCtx.Done():
				return
			case <-s.stepWake:
			case <-s.deps.Clock.After(localSearchPoll):
			}
			if s.unwanted(stepCtx) {
				gone = true
				cancel()
				return
			}
		}
	}()
	err = run(stepCtx)
	cancel()
	<-watched
	return gone, err
}

// localDemand is what the supervisor reads on each poll: whether the user said yes, and whether a bot needs the search.
type localDemand struct {
	on     bool
	needed bool
}

func (d localDemand) wanted() bool { return d.on && d.needed }

// idle is the phase of an instance that is not wanted: not enabled while the user has not said yes, off otherwise.
func (d localDemand) idle() outbound.LocalSearchPhase {
	if !d.on {
		return outbound.LocalSearchNotEnabled
	}
	return outbound.LocalSearchOff
}

func (s *LocalSearch) demand(ctx context.Context) (localDemand, error) {
	enabled, answered, err := s.deps.Consent.GetSearchConsent(ctx)
	if err != nil {
		return localDemand{}, fmt.Errorf("read the search consent: %w", err)
	}
	if !answered || !enabled {
		return localDemand{}, nil
	}
	_, saved, err := s.deps.Settings.GetSearchSettings(ctx)
	if err != nil {
		return localDemand{}, fmt.Errorf("read web search settings: %w", err)
	}
	if saved {
		return localDemand{on: true}, nil
	}
	bots, err := s.deps.Bots.ListBots(ctx)
	if err != nil {
		return localDemand{}, fmt.Errorf("list bots: %w", err)
	}
	for _, bot := range bots {
		if !bot.Paused() && bot.Has(models.ToolWeb) {
			return localDemand{on: true, needed: true}, nil
		}
	}
	return localDemand{on: true}, nil
}

// unwanted reports whether the demand has ended. An unknown demand is not an end: it is read again on the next poll.
func (s *LocalSearch) unwanted(ctx context.Context) bool {
	demand, err := s.demand(ctx)
	return err == nil && !demand.wanted()
}

// endIdle stops the instance after its demand ended during a step, and sets the phase the demand now shows.
func (s *LocalSearch) endIdle(ctx context.Context) {
	phase := outbound.LocalSearchOff
	if demand, err := s.demand(ctx); err == nil {
		phase = demand.idle()
	}
	s.halt(phase)
}

// exitError is the failure an exit is logged with: the server log tail when the process keeps one, so the cause is in the log.
func exitError(process outbound.LocalSearchProcess) error {
	tailer, ok := process.(outbound.LocalSearchLogTailer)
	if !ok {
		return errLocalSearchExited
	}
	tail := strings.TrimSpace(tailer.LogTail())
	if tail == "" {
		return errLocalSearchExited
	}
	return fmt.Errorf("%w; server log: %s", errLocalSearchExited, tail)
}

// fail records a failed installation or start and logs it once. The log is written before the phase changes, so a reader
// that sees the failure sees its log line too.
func (s *LocalSearch) fail(err error) {
	if s.deps.Log != nil {
		s.deps.Log.Failed(err)
	}
	s.failed(err)
}

// failed records the failure and waits before the next attempt.
func (s *LocalSearch) failed(err error) {
	s.retryAt = s.deps.Clock.Now().Add(localSearchRetry)
	s.set(outbound.LocalSearchStatus{Phase: outbound.LocalSearchFailed, Detail: err.Error()})
}

func (s *LocalSearch) logExited(err error) {
	if s.deps.Log != nil {
		s.deps.Log.Exited(err)
	}
}

// halt ends the instance, if one runs, and sets the phase. A past failure is forgotten, so new demand tries again at once.
func (s *LocalSearch) halt(phase outbound.LocalSearchPhase) {
	if s.process != nil {
		s.process.Stop()
		s.process = nil
	}
	s.retryAt = time.Time{}
	s.set(outbound.LocalSearchStatus{Phase: phase})
}
