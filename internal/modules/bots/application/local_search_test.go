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

// searchClock hands every wait to the test: a poll happens only when the test sends a tick.
type searchClock struct {
	mu    sync.Mutex
	now   time.Time
	ticks chan time.Time
	// waiting receives each time the supervisor is about to wait, which is when a round is over.
	waiting chan struct{}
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
	c.waiting <- struct{}{}
	return c.ticks
}

type searchProcess struct {
	done chan struct{}
	once sync.Once
}

func (p *searchProcess) URL() string           { return "http://127.0.0.1:4000" }
func (p *searchProcess) Done() <-chan struct{} { return p.done }
func (p *searchProcess) Stop()                 { p.once.Do(func() { close(p.done) }) }

type searchEngine struct {
	installErr error
	installs   int
	processes  []*searchProcess
	// onInstall and onStart run inside the call, where a test can change the demand.
	onInstall func()
	onStart   func()
}

func (e *searchEngine) Install(context.Context) error {
	e.installs++
	if e.onInstall != nil {
		e.onInstall()
	}
	return e.installErr
}

func (e *searchEngine) Start(context.Context) (outbound.LocalSearchProcess, error) {
	if e.onStart != nil {
		e.onStart()
	}
	process := &searchProcess{done: make(chan struct{})}
	e.processes = append(e.processes, process)
	return process, nil
}

type searchFixture struct {
	repo   *fakeRepo
	store  *webStore
	engine *searchEngine
	clock  *searchClock
	search *application.LocalSearch
}

// run starts the supervisor and returns after its first round. poll performs one more round; stop ends Run. Reading and
// changing the fixture is safe between those calls.
func run(t *testing.T, f *searchFixture) (poll func(), stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- f.search.Run(ctx) }()
	<-f.clock.waiting
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			for {
				select {
				case <-f.clock.waiting:
				case err := <-done:
					require.NoError(t, err)
					return
				}
			}
		})
	}
	t.Cleanup(stop)
	return func() {
		f.clock.ticks <- time.Time{}
		<-f.clock.waiting
	}, stop
}

func newSearchFixture() *searchFixture {
	f := &searchFixture{
		repo: newFakeRepo(), store: newWebStore(), engine: &searchEngine{},
		clock: &searchClock{ticks: make(chan time.Time), waiting: make(chan struct{})},
	}
	f.search = application.NewLocalSearch(application.LocalSearchDeps{Engine: f.engine, Bots: f.repo, Settings: f.store, Clock: f.clock})
	return f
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
			poll, _ := run(t, f)
			poll()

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

func TestLocalSearchStopsWhenTheDemandEndsAndOnShutdown(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	poll, stop := run(t, f)

	// The supervisor is waiting here, so the repository can change.
	addSearchBot(t, f, true, models.ToolWeb)
	poll()
	assert.Equal(t, outbound.LocalSearchOff, f.search.Status().Phase)
	assertStopped(t, f.engine.processes[0])

	addSearchBot(t, f, false, models.ToolWeb)
	poll()
	stop()
	require.Len(t, f.engine.processes, 2)
	assertStopped(t, f.engine.processes[1])
}

func TestLocalSearchDoesNotStartWhenTheProviderIsSavedDuringInstall(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	f.engine.onInstall = func() { f.store.searchSet = true }

	run(t, f)

	assertNotStarted(t, f)
}

func TestLocalSearchDoesNotStartWhenTheBotIsPausedDuringInstall(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	paused := searchBot(t, true, models.ToolWeb)
	f.engine.onInstall = func() { f.repo.bots[paused.ID()] = paused }

	run(t, f)

	assertNotStarted(t, f)
}

func TestLocalSearchStopsWhenTheDemandEndsDuringStart(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	f.engine.onStart = func() { f.store.searchSet = true }

	run(t, f)

	assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchOff}, f.search.Status())
	require.Len(t, f.engine.processes, 1)
	assertStopped(t, f.engine.processes[0])
}

func assertNotStarted(t *testing.T, f *searchFixture) {
	t.Helper()
	assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchOff}, f.search.Status())
	assert.Equal(t, 1, f.engine.installs)
	assert.Empty(t, f.engine.processes, "no instance is started once the demand is gone")
}

func TestLocalSearchWaitsAfterAFailure(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	f.engine.installErr = errors.New("no network")
	poll, _ := run(t, f)

	assert.Equal(t, outbound.LocalSearchStatus{Phase: outbound.LocalSearchFailed, Detail: "no network"}, f.search.Status())
	assert.Equal(t, 1, f.engine.installs)

	f.engine.installErr = nil
	f.clock.advance(11 * time.Minute)
	poll()
	assert.Equal(t, outbound.LocalSearchRunning, f.search.Status().Phase)
}

func TestLocalSearchReportsAnUnexpectedExit(t *testing.T) {
	f := newSearchFixture()
	addSearchBot(t, f, false, models.ToolWeb)
	poll, _ := run(t, f)

	f.engine.processes[0].Stop()
	<-f.clock.waiting // the exit wakes the supervisor by itself
	poll()

	assert.Equal(t, outbound.LocalSearchFailed, f.search.Status().Phase)
	assert.Len(t, f.engine.processes, 1, "no restart before the pause ends")
}

func TestLocalSearchWithoutEngineIsDisabled(t *testing.T) {
	search := application.NewLocalSearch(application.LocalSearchDeps{})

	require.NoError(t, search.Run(context.Background()))
	assert.Equal(t, outbound.LocalSearchDisabled, search.Status().Phase)
}

func assertStopped(t *testing.T, process *searchProcess) {
	t.Helper()
	select {
	case <-process.done:
	default:
		t.Error("the instance was left running")
	}
}
