package application

import (
	"context"
	"fmt"
	"sync"
	"time"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

const (
	// localSearchPoll is how often the demand is read. Bots change from several screens and tools, so it is polled.
	localSearchPoll = 5 * time.Second
	// localSearchRetry is the pause after a failed installation or start, and after the instance exits by itself.
	localSearchRetry = 10 * time.Minute
)

// LocalSearchDeps are the dependencies of the managed search instance. A nil Engine turns it off.
type LocalSearchDeps struct {
	Engine   outbound.LocalSearchEngine
	Bots     outbound.BotRepository
	Settings outbound.WebSettingsStore
	Clock    outbound.ScheduleClock
}

// LocalSearch keeps the managed search instance running while it is needed: some bot that is not paused has the web
// toolset and no search provider is saved.
type LocalSearch struct {
	deps LocalSearchDeps

	mu     sync.Mutex
	status outbound.LocalSearchStatus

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
	return &LocalSearch{deps: deps, status: outbound.LocalSearchStatus{Phase: phase}}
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
	defer s.stop()
	for ctx.Err() == nil {
		s.reconcile(ctx)
		var exited <-chan struct{}
		if s.process != nil {
			exited = s.process.Done()
		}
		select {
		case <-ctx.Done():
		case <-exited:
			s.process.Stop()
			s.process = nil
			s.fail(fmt.Errorf("the instance exited unexpectedly"))
		case <-s.deps.Clock.After(localSearchPoll):
		}
	}
	return nil
}

// reconcile brings the instance in line with the demand. Installing and starting block it; ctx cancels them.
func (s *LocalSearch) reconcile(ctx context.Context) {
	wanted, err := s.wanted(ctx)
	if err != nil {
		// The demand is unknown: leave things as they are and read it again on the next poll.
		return
	}
	if !wanted {
		s.stop()
		return
	}
	if s.process != nil || s.deps.Clock.Now().Before(s.retryAt) {
		return
	}
	s.set(outbound.LocalSearchStatus{Phase: outbound.LocalSearchInstalling})
	if err := s.deps.Engine.Install(ctx); err != nil {
		s.fail(err)
		return
	}
	// Installing takes minutes: the demand may have ended meanwhile. An unknown demand is read again on the next poll.
	if wanted, err := s.wanted(ctx); err == nil && !wanted {
		s.stop()
		return
	}
	s.set(outbound.LocalSearchStatus{Phase: outbound.LocalSearchStarting})
	process, err := s.deps.Engine.Start(ctx)
	if err != nil {
		s.fail(err)
		return
	}
	// Starting waits for the instance to answer, which also takes time: stop it if the demand ended meanwhile.
	if wanted, err := s.wanted(ctx); err == nil && !wanted {
		process.Stop()
		s.stop()
		return
	}
	s.process = process
	s.set(outbound.LocalSearchStatus{Phase: outbound.LocalSearchRunning, URL: process.URL()})
}

func (s *LocalSearch) wanted(ctx context.Context) (bool, error) {
	_, saved, err := s.deps.Settings.GetSearchSettings(ctx)
	if err != nil {
		return false, fmt.Errorf("read web search settings: %w", err)
	}
	if saved {
		return false, nil
	}
	bots, err := s.deps.Bots.ListBots(ctx)
	if err != nil {
		return false, fmt.Errorf("list bots: %w", err)
	}
	for _, bot := range bots {
		if !bot.Paused() && bot.Has(models.ToolWeb) {
			return true, nil
		}
	}
	return false, nil
}

func (s *LocalSearch) fail(err error) {
	s.retryAt = s.deps.Clock.Now().Add(localSearchRetry)
	s.set(outbound.LocalSearchStatus{Phase: outbound.LocalSearchFailed, Detail: err.Error()})
}

// stop ends the instance and forgets a past failure, so new demand tries again at once.
func (s *LocalSearch) stop() {
	if s.process != nil {
		s.process.Stop()
		s.process = nil
	}
	s.retryAt = time.Time{}
	s.set(outbound.LocalSearchStatus{Phase: outbound.LocalSearchOff})
}
