package application_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// searchClock hands every wait to the test. A wait ends when the test fires the waits registered so far; the supervisor
// and the watcher of a running step may both be waiting.
type searchClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []chan time.Time
}

func (c *searchClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *searchClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *searchClock) After(time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.waiters = append(c.waiters, ch)
	return ch
}

// fire ends every wait registered so far and reports whether there was one.
func (c *searchClock) fire() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ch := range c.waiters {
		ch <- time.Time{}
	}
	fired := len(c.waiters) > 0
	c.waiters = nil
	return fired
}

func (c *searchClock) waiting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.waiters) > 0
}

type searchProcess struct {
	done chan struct{}
	once sync.Once
}

func (p *searchProcess) URL() string           { return "http://127.0.0.1:4000" }
func (p *searchProcess) Done() <-chan struct{} { return p.done }
func (p *searchProcess) Stop()                 { p.once.Do(func() { close(p.done) }) }

// tailedProcess is an instance that keeps its server log, as the real one does.
type tailedProcess struct {
	*searchProcess
	tail string
}

func (p *tailedProcess) LogTail() string { return p.tail }

type searchEngine struct {
	mu sync.Mutex
	// tail is the server log an instance launched from now on keeps; empty means the instance keeps none.
	tail       string
	installErr error
	installs   int
	processes  []*searchProcess
	// block makes Install or Start wait for its context, as a long download or a slow start does.
	blockInstall bool
	blockStart   bool
	// cancelled counts the steps that ended because their context was cancelled.
	cancelled int
	// onInstall and onStart run inside the call, where a test can change the demand.
	onInstall func()
	onStart   func()
	// startCtx is the context the last Start call received.
	startCtx context.Context
}

func (e *searchEngine) Install(ctx context.Context) error {
	e.mu.Lock()
	e.installs++
	onInstall, block, err := e.onInstall, e.blockInstall, e.installErr
	e.mu.Unlock()
	if onInstall != nil {
		onInstall()
	}
	if block {
		<-ctx.Done()
		e.cancel()
		return ctx.Err()
	}
	return err
}

func (e *searchEngine) Start(ctx context.Context) (outbound.LocalSearchProcess, error) {
	e.mu.Lock()
	e.startCtx = ctx
	e.mu.Unlock()
	if e.onStart != nil {
		e.onStart()
	}
	if e.blockStart {
		<-ctx.Done()
		e.cancel()
		return nil, ctx.Err()
	}
	process := &searchProcess{done: make(chan struct{})}
	e.mu.Lock()
	e.processes = append(e.processes, process)
	tail := e.tail
	e.mu.Unlock()
	if tail != "" {
		return &tailedProcess{searchProcess: process, tail: tail}, nil
	}
	return process, nil
}

func (e *searchEngine) cancel() {
	e.mu.Lock()
	e.cancelled++
	e.mu.Unlock()
}

// startContext returns the context the last Start call received.
func (e *searchEngine) startContext() context.Context {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.startCtx
}

// started returns how many instances were launched.
func (e *searchEngine) started() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.processes)
}

// consentStore is the answer to the first-run question.
type consentStore struct {
	answered bool
	enabled  bool
	// err makes the read fail, as a database error does.
	err error
}

func (c *consentStore) GetSearchConsent(context.Context) (bool, bool, error) {
	if c.err != nil {
		return false, false, c.err
	}
	return c.enabled, c.answered, nil
}

func (c *consentStore) SaveSearchConsent(_ context.Context, enabled bool) error {
	c.answered, c.enabled = true, enabled
	return nil
}

func (c *consentStore) ChooseSearchConsent(_ context.Context, enabled bool) (bool, error) {
	if c.answered {
		return false, nil
	}
	c.answered, c.enabled = true, enabled
	return true, nil
}

// searchLog records what the supervisor reports.
type searchLog struct {
	failed []error
	exited []error
}

func (l *searchLog) Failed(err error) { l.failed = append(l.failed, err) }
func (l *searchLog) Exited(err error) { l.exited = append(l.exited, err) }

type searchFixture struct {
	repo    *fakeRepo
	store   *webStore
	consent *consentStore
	engine  *searchEngine
	clock   *searchClock
	log     *searchLog
	search  *application.LocalSearch
}

func newSearchFixture() *searchFixture {
	f := &searchFixture{
		repo: newFakeRepo(), store: newWebStore(), engine: &searchEngine{}, consent: &consentStore{answered: true, enabled: true},
		clock: &searchClock{}, log: &searchLog{},
	}
	f.search = application.NewLocalSearch(application.LocalSearchDeps{
		Engine: f.engine, Bots: f.repo, Settings: f.store, Consent: f.consent, Clock: f.clock, Log: f.log,
	})
	return f
}

// start runs the supervisor in its own goroutine. The returned stop cancels it and waits until Run has returned, which is
// when no instance and no step is left running.
func start(t *testing.T, f *searchFixture) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.search.Run(ctx) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Fatal("the supervisor did not return after its context ended")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

// parked waits until the supervisor waits for its next poll, with its phase settled.
func parked(t *testing.T, f *searchFixture) {
	t.Helper()
	require.Eventually(t, func() bool {
		phase := f.search.Status().Phase
		return f.clock.waiting() && phase != outbound.LocalSearchInstalling && phase != outbound.LocalSearchStarting
	}, 5*time.Second, time.Millisecond)
}

// pollUntil makes the supervisor read the demand until check holds. A poll that lands while a step runs is not lost: it is
// repeated, and each poll is idempotent.
func pollUntil(t *testing.T, f *searchFixture, check func() bool) {
	t.Helper()
	require.Eventually(t, func() bool {
		if check() {
			return true
		}
		f.clock.fire()
		return false
	}, 5*time.Second, 10*time.Millisecond)
}

// pollOnce makes the supervisor read the demand once and waits until it is parked again.
func pollOnce(t *testing.T, f *searchFixture) {
	t.Helper()
	parked(t, f)
	f.clock.fire()
	parked(t, f)
}

func searchBot(t *testing.T, paused bool, toolsets ...models.Toolset) models.Bot {
	t.Helper()
	bot, err := models.NewBot("b1", models.BotSpec{
		Name: "b1", Chat: models.ModelRef{ProviderID: "p", Model: "m"}, Workdir: t.TempDir(), Toolsets: toolsets, Paused: paused,
	})
	require.NoError(t, err)
	return bot
}

func addSearchBot(t *testing.T, f *searchFixture, paused bool, toolsets ...models.Toolset) {
	t.Helper()
	bot := searchBot(t, paused, toolsets...)
	f.repo.bots[bot.ID()] = bot
}

func TestLocalSearchRunsOnlyForAnActiveWebBot(t *testing.T) {
	cases := map[string]struct {
		paused  bool
		toolset models.Toolset
		saved   bool
		running bool
	}{
		"active web bot":    {toolset: models.ToolWeb, running: true},
		"paused bot":        {toolset: models.ToolWeb, paused: true},
		"bot without web":   {toolset: models.ToolNotify},
		"provider is saved": {toolset: models.ToolWeb, saved: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newSearchFixture()
			addSearchBot(t, f, tc.paused, tc.toolset)
			f.store.searchSet = tc.saved
			start(t, f)
			parked(t, f)

			status := f.search.Status()
			if !tc.running {
				assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchOff}, status)
				assert.Zero(t, f.engine.installs)
				return
			}
			assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchRunning, URL: "http://127.0.0.1:4000"}, status)
			assert.Len(t, f.engine.processes, 1, "one instance, however many polls")
		})
	}
}

func TestLocalSearchNothingRunsWithoutAYes(t *testing.T) {
	cases := map[string]outbound.SearchConsentStore{
		"never answered": &consentStore{},
		"declined":       &consentStore{answered: true, enabled: false},
	}
	for name, consent := range cases {
		t.Run(name, func(t *testing.T) {
			f := newSearchFixture()
			f.search = application.NewLocalSearch(application.LocalSearchDeps{
				Engine: f.engine, Bots: f.repo, Settings: f.store, Consent: consent, Clock: f.clock, Log: f.log,
			})
			addSearchBot(t, f, false, models.ToolWeb)
			start(t, f)
			parked(t, f)

			assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchNotEnabled}, f.search.Status())
			assert.Zero(t, f.engine.installs, "nothing is downloaded without a yes")
			assert.Empty(t, f.engine.processes)
		})
	}
}

func TestLocalSearchStartsAfterTheYesAndStopsOnTheNo(t *testing.T) {
	f := newSearchFixture()
	f.consent.answered, f.consent.enabled = false, false
	addSearchBot(t, f, false, models.ToolWeb)
	stop := start(t, f)
	parked(t, f)
	require.Equal(t, outbound.LocalSearchNotEnabled, f.search.Status().Phase)

	require.NoError(t, f.consent.SaveSearchConsent(context.Background(), true))
	pollUntil(t, f, func() bool { return f.search.Status().Phase == outbound.LocalSearchRunning })
	require.Len(t, f.engine.processes, 1)

	require.NoError(t, f.consent.SaveSearchConsent(context.Background(), false))
	pollUntil(t, f, func() bool { return f.search.Status().Phase == outbound.LocalSearchNotEnabled })
	assertStopped(t, f.engine.processes[0])
	stop()
}

func TestLocalSearchStopsWhenTheDemandEndsAndOnShutdown(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	stop := start(t, f)
	parked(t, f)

	addSearchBot(t, f, true, models.ToolWeb)
	pollUntil(t, f, func() bool { return f.search.Status().Phase == outbound.LocalSearchOff })
	assertStopped(t, f.engine.processes[0])

	addSearchBot(t, f, false, models.ToolWeb)
	pollUntil(t, f, func() bool { return f.engine.started() == 2 })
	stop()
	assertStopped(t, f.engine.processes[1])
}

func TestLocalSearchDoesNotStartWhenTheProviderIsSavedDuringInstall(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	f.engine.onInstall = func() { f.store.searchSet = true }

	start(t, f)
	parked(t, f)

	assertNotStarted(t, f)
}

func TestLocalSearchDoesNotStartWhenTheBotIsPausedDuringInstall(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	paused := searchBot(t, true, models.ToolWeb)
	f.engine.onInstall = func() { f.repo.bots[paused.ID()] = paused }

	start(t, f)
	parked(t, f)

	assertNotStarted(t, f)
}

func TestLocalSearchStopsWhenTheDemandEndsDuringStart(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	f.engine.onStart = func() { f.store.searchSet = true }

	start(t, f)
	parked(t, f)

	assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchOff}, f.search.Status())
	require.Len(t, f.engine.processes, 1)
	assertStopped(t, f.engine.processes[0])
}

// The install waits for its context. A demand that ends while it runs cancels it, without a failure or a log line.
func TestLocalSearchCancelsAnInstallWhenTheDemandEnds(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	f.engine.blockInstall = true
	stop := start(t, f)
	require.Eventually(t, func() bool { return f.search.Status().Phase == outbound.LocalSearchInstalling }, 5*time.Second, time.Millisecond)

	f.store.searchSet = true
	pollUntil(t, f, func() bool { return f.search.Status().Phase == outbound.LocalSearchOff })
	assert.Equal(t, 1, f.engine.cancelled)
	assert.Empty(t, f.engine.processes)
	assert.Empty(t, f.log.failed, "a cancelled install is not a failure")
	stop()
}

// The start waits for its context. A demand that ends while it runs cancels it and no instance is left.
func TestLocalSearchCancelsAStartWhenTheDemandEnds(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	f.engine.blockStart = true
	stop := start(t, f)
	require.Eventually(t, func() bool { return f.search.Status().Phase == outbound.LocalSearchStarting }, 5*time.Second, time.Millisecond)

	addSearchBot(t, f, true, models.ToolWeb)
	pollUntil(t, f, func() bool { return f.search.Status().Phase == outbound.LocalSearchOff })
	assert.Equal(t, 1, f.engine.cancelled)
	assert.Empty(t, f.engine.processes)
	stop()
}

func TestLocalSearchWaitsAfterAFailureAndLogsItOnce(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	f.engine.installErr = errors.New("no network")
	stop := start(t, f)
	parked(t, f)

	assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchFailed, Detail: "no network"}, f.search.Status())
	assert.Equal(t, 1, f.engine.installs)
	assert.Equal(t, []error{f.engine.installErr}, f.log.failed)

	// A poll inside the pause does not try again; the one after it does.
	pollOnce(t, f)
	assert.Equal(t, 1, f.engine.installs)
	f.engine.installErr = nil
	f.clock.advance(11 * time.Minute)
	pollUntil(t, f, func() bool { return f.search.Status().Phase == outbound.LocalSearchRunning })
	assert.Len(t, f.log.failed, 1, "logged once per occurrence")
	stop()
}

func TestLocalSearchReportsAnUnexpectedExitOnce(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	stop := start(t, f)
	parked(t, f)

	f.engine.processes[0].Stop()
	require.Eventually(t, func() bool { return f.search.Status().Phase == outbound.LocalSearchFailed }, 5*time.Second, time.Millisecond)

	assert.Equal(t, []error{errors.New("the instance exited unexpectedly")}, f.log.exited)
	assert.Empty(t, f.log.failed)
	pollOnce(t, f)
	assert.Equal(t, 1, f.engine.started(), "no restart before the pause ends")
	stop()
}

func TestLocalSearchWithoutEngineIsDisabled(t *testing.T) {
	search := application.NewLocalSearch(application.LocalSearchDeps{})

	require.NoError(t, search.Run(context.Background()))
	assert.Equal(t, outbound.LocalSearchDisabled, search.Status().Phase)
}

// waitApplied waits for the supervisor to read the answer. A supervisor that never reads it fails the test.
func waitApplied(t *testing.T, applied <-chan struct{}) {
	t.Helper()
	select {
	case <-applied:
	case <-time.After(2 * time.Second):
		t.Fatal("the supervisor did not read the answer")
	}
}

// The exit of an instance is logged with the tail of its server log, so the cause is in the log.
func TestLocalSearchExitLogsTheServerLogTail(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	f.engine.tail = "ImportError: no module named searx"
	stop := start(t, f)
	parked(t, f)

	f.engine.processes[0].Stop()
	require.Eventually(t, func() bool { return f.search.Status().Phase == outbound.LocalSearchFailed }, 5*time.Second, time.Millisecond)

	require.Len(t, f.log.exited, 1)
	assert.ErrorContains(t, f.log.exited[0], "the instance exited unexpectedly")
	assert.ErrorContains(t, f.log.exited[0], "ImportError: no module named searx")
	stop()
}

// Turning the search off and on between two rounds is one change of the answer: the pause after a failure does not hold it.
func TestLocalSearchAChangeMadeAfterAFailureRetriesAtOnce(t *testing.T) {
	ctx := context.Background()
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	f.engine.installErr = errors.New("no network")
	stop := start(t, f)
	parked(t, f)
	require.Equal(t, outbound.LocalSearchFailed, f.search.Status().Phase)

	f.engine.installErr = nil
	require.NoError(t, f.consent.SaveSearchConsent(ctx, false))
	require.NoError(t, f.consent.SaveSearchConsent(ctx, true))
	waitApplied(t, f.search.Apply())

	require.Eventually(t, func() bool { return f.search.Status().Phase == outbound.LocalSearchRunning }, 2*time.Second, time.Millisecond)
	assert.Equal(t, 2, f.engine.installs, "retried without waiting the ten minutes")
	stop()
}

// Once Apply has answered, the phase already follows the answer: the screens do not show the old state until the next poll.
func TestLocalSearchApplyAnswersWithThePhaseOfTheAnswer(t *testing.T) {
	ctx := context.Background()
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	stop := start(t, f)
	parked(t, f)
	require.Equal(t, outbound.LocalSearchRunning, f.search.Status().Phase)

	require.NoError(t, f.consent.SaveSearchConsent(ctx, false))
	waitApplied(t, f.search.Apply())

	assert.Equal(t, outbound.LocalSearchNotEnabled, f.search.Status().Phase)
	assertStopped(t, f.engine.processes[0])
	stop()
}

// Turning the search off while it installs cancels the install at once, not at the next poll.
func TestLocalSearchTurningOffCancelsAnInstallAtOnce(t *testing.T) {
	ctx := context.Background()
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	f.engine.blockInstall = true
	stop := start(t, f)
	require.Eventually(t, func() bool { return f.search.Status().Phase == outbound.LocalSearchInstalling }, 5*time.Second, time.Millisecond)

	require.NoError(t, f.consent.SaveSearchConsent(ctx, false))
	waitApplied(t, f.search.Apply())

	assert.Equal(t, outbound.LocalSearchNotEnabled, f.search.Status().Phase)
	assert.Equal(t, 1, f.engine.cancelled)
	stop()
}

// A failing read of the consent is not an answer. With nothing running, nothing is installed or started; with an instance
// running, the instance is left as it is.
func TestLocalSearchFailingConsentReadChangesNothing(t *testing.T) {
	t.Run("nothing running: nothing is installed or started", func(t *testing.T) {
		f := newSearchFixture()
		addSearchBot(t, f, false, models.ToolWeb)
		f.consent.err = errors.New("database is locked")
		start(t, f)
		parked(t, f)
		pollOnce(t, f)

		assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchOff}, f.search.Status())
		assert.Zero(t, f.engine.installs)
		assert.Empty(t, f.engine.processes)
		assert.Empty(t, f.log.failed)
	})

	t.Run("running instance: it is left as it is", func(t *testing.T) {
		f := newSearchFixture()
		addSearchBot(t, f, false, models.ToolWeb)
		stop := start(t, f)
		parked(t, f)
		require.Equal(t, outbound.LocalSearchRunning, f.search.Status().Phase)
		require.Len(t, f.engine.processes, 1)

		f.consent.err = errors.New("database is locked")
		pollOnce(t, f)
		pollOnce(t, f)

		assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchRunning, URL: "http://127.0.0.1:4000"}, f.search.Status())
		assert.Equal(t, 1, f.engine.installs)
		assert.Equal(t, 1, f.engine.started())
		assertRunning(t, f.engine.processes[0])
		assert.Empty(t, f.log.failed)
		stop()
		assertStopped(t, f.engine.processes[0])
	})
}

// The context Start receives only bounds the wait for the instance to answer. Once the step ends that context is done, and
// the instance keeps running through later polls.
func TestLocalSearchInstanceOutlivesTheStartContext(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	stop := start(t, f)
	parked(t, f)
	require.Equal(t, outbound.LocalSearchRunning, f.search.Status().Phase)
	require.Len(t, f.engine.processes, 1)

	startCtx := f.engine.startContext()
	require.NotNil(t, startCtx)
	require.Error(t, startCtx.Err(), "the step has ended, so the context Start received is done")

	for i := 0; i < 3; i++ {
		pollOnce(t, f)
	}
	assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchRunning, URL: "http://127.0.0.1:4000"}, f.search.Status())
	assert.Equal(t, 1, f.engine.started(), "one instance, however many polls")
	assertRunning(t, f.engine.processes[0])
	stop()
	assertStopped(t, f.engine.processes[0])
}

func assertNotStarted(t *testing.T, f *searchFixture) {
	t.Helper()
	assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchOff}, f.search.Status())
	assert.Equal(t, 1, f.engine.installs)
	assert.Empty(t, f.engine.processes, "no instance is started once the demand is gone")
}

func assertStopped(t *testing.T, process *searchProcess) {
	t.Helper()
	select {
	case <-process.done:
	default:
		t.Error("the instance was left running")
	}
}

func assertRunning(t *testing.T, process *searchProcess) {
	t.Helper()
	select {
	case <-process.done:
		t.Error("the instance stopped")
	default:
	}
}
