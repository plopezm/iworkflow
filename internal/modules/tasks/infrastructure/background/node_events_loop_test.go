package background

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// fakeNodeStream replays script, then ends with end. A blocking stream waits until it is closed instead.
type fakeNodeStream struct {
	script []outbound.NodeEvent
	end    error
	block  bool
	closed chan struct{}
	once   sync.Once
	mu     sync.Mutex
	closes int
	// before runs when the script is empty, just before the end is returned: a test moves the clock here, so a stream
	// stays open for a chosen time without waiting.
	before func()
}

func newFakeStream(end error, block bool, script ...outbound.NodeEvent) *fakeNodeStream {
	return &fakeNodeStream{script: script, end: end, block: block, closed: make(chan struct{})}
}

func (s *fakeNodeStream) Next() (outbound.NodeEvent, error) {
	s.mu.Lock()
	if len(s.script) > 0 {
		event := s.script[0]
		s.script = s.script[1:]
		s.mu.Unlock()
		return event, nil
	}
	s.mu.Unlock()
	if s.block {
		<-s.closed
		return outbound.NodeEvent{}, errors.New("stream closed")
	}
	if s.before != nil {
		s.before()
	}
	return outbound.NodeEvent{}, s.end
}

func (s *fakeNodeStream) Close() error {
	s.mu.Lock()
	s.closes++
	s.mu.Unlock()
	s.once.Do(func() { close(s.closed) })
	return nil
}

// openResult is what one OpenNodeEvents call of a node answers.
type openResult struct {
	stream *fakeNodeStream
	err    error
}

// fakeNodeEvents answers the opens of each node in order; an open with no answer left fails.
type fakeNodeEvents struct {
	mu      sync.Mutex
	answers map[string][]openResult
	opened  []string
}

func (f *fakeNodeEvents) OpenNodeEvents(_ context.Context, nodeID string) (outbound.NodeEventStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, nodeID)
	answers := f.answers[nodeID]
	if len(answers) == 0 {
		return nil, errors.New("node unreachable")
	}
	f.answers[nodeID] = answers[1:]
	if answers[0].err != nil {
		return nil, answers[0].err
	}
	return answers[0].stream, nil
}

func (f *fakeNodeEvents) openedNodes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.opened...)
}

// fakeCatalog lists the enabled nodes; each call answers with the next list of the script, the last one repeated.
type fakeCatalog struct {
	mu     sync.Mutex
	script [][]outbound.NodeOption
	calls  int
}

func (c *fakeCatalog) Enabled(context.Context) ([]outbound.NodeOption, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	index := min(c.calls, len(c.script)-1)
	c.calls++
	return c.script[index], nil
}

func (c *fakeCatalog) Get(context.Context, string) (outbound.NodeOption, bool, error) {
	return outbound.NodeOption{}, false, nil
}

// fakeWorktreeTasks maps "node|worktree" to a task.
type fakeWorktreeTasks map[string]models.TaskID

func (f fakeWorktreeTasks) TaskAt(_ context.Context, nodeID string, worktree string) (models.TaskID, bool, error) {
	id, ok := f[nodeID+"|"+worktree]
	return id, ok, nil
}

// recordingSink keeps the events the sink was handed, with their task.
type recordingSink struct {
	mu     sync.Mutex
	events []handled
}

type handled struct {
	task  models.TaskID
	event models.AgentEvent
}

func (s *recordingSink) Handle(_ context.Context, taskID models.TaskID, event models.AgentEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, handled{task: taskID, event: event})
}

func (s *recordingSink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.events)
}

func (s *recordingSink) snapshot() []handled {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]handled(nil), s.events...)
}

// recordingSleep records each backoff and stops the loop after count of them.
type recordingSleep struct {
	mu        sync.Mutex
	durations []time.Duration
	count     int
	cancel    context.CancelFunc
}

func (r *recordingSleep) sleep(ctx context.Context, d time.Duration) error {
	r.mu.Lock()
	r.durations = append(r.durations, d)
	done := len(r.durations) >= r.count
	r.mu.Unlock()
	if done {
		r.cancel()
	}
	return ctx.Err()
}

func (r *recordingSleep) recorded() []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]time.Duration(nil), r.durations...)
}

// runLoop starts RunNodeEvents in a goroutine and returns the channel that receives its result.
func runLoop(ctx context.Context, cfg NodeEventsConfig) <-chan error {
	done := make(chan error, 1)
	go func() { done <- RunNodeEvents(ctx, cfg) }()
	return done
}

// awaitLoop waits for the loop to return, failing the test if it does not.
func awaitLoop(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		require.FailNow(t, "the node events loop did not stop")
	}
}

func awaitCount(t *testing.T, sink *recordingSink, want int) {
	t.Helper()
	require.Eventually(t, func() bool { return sink.count() >= want }, 10*time.Second, time.Millisecond)
}

func silent() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// Every hook of a node is handed to the sink as the agent event it reports, for the task of its worktree. A worktree no
// active task holds, and a payload that is not an agent event, are dropped.
func TestNodeEventsDeliverEachHookToTheTaskOfItsWorktree(t *testing.T) {
	task := models.TaskIDFromUUID(uuid.New())
	events := &fakeNodeEvents{answers: map[string][]openResult{"node-ana": {{stream: newFakeStream(io.EOF, true,
		outbound.NodeEvent{Seq: 1, Worktree: "ws/task-1", Payload: []byte(`{"type":"agent_start"}`)},
		outbound.NodeEvent{Seq: 2, Worktree: "ws/gone", Payload: []byte(`{"type":"agent_start"}`)},
		outbound.NodeEvent{Seq: 3, Worktree: "ws/task-1", Payload: []byte(`not json`)},
		outbound.NodeEvent{Seq: 4, Worktree: "ws/task-1", Payload: []byte(`{"type":"agent_settled"}`)},
	)}}}}
	sink := &recordingSink{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := runLoop(ctx, NodeEventsConfig{
		Nodes:  &fakeCatalog{script: [][]outbound.NodeOption{{{ID: "node-ana"}}}},
		Events: events,
		Tasks:  fakeWorktreeTasks{"node-ana|ws/task-1": task},
		Sink:   sink,
		Sleep:  (&recordingSleep{count: 1 << 30, cancel: cancel}).sleep,
		Tick:   time.Hour,
		Logger: silent(),
	})
	awaitCount(t, sink, 2)
	cancel()
	awaitLoop(t, done)

	assert.Equal(t, []handled{
		{task: task, event: models.RunStarted{}},
		{task: task, event: models.RunSettled{}},
	}, sink.snapshot())
}

// A stream that fails is reopened after a backoff that doubles from one second and stops at one minute.
func TestNodeEventsReconnectWithAnExponentialBackoffCappedAtAMinute(t *testing.T) {
	answers := make([]openResult, 0, 8)
	for range 8 {
		answers = append(answers, openResult{err: errors.New("node unreachable")})
	}
	events := &fakeNodeEvents{answers: map[string][]openResult{"node-ana": answers}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	backoff := &recordingSleep{count: 8, cancel: cancel}

	done := runLoop(ctx, NodeEventsConfig{
		Nodes:  &fakeCatalog{script: [][]outbound.NodeOption{{{ID: "node-ana"}}}},
		Events: events,
		Tasks:  fakeWorktreeTasks{},
		Sink:   &recordingSink{},
		Sleep:  backoff.sleep,
		Tick:   time.Hour,
		Logger: silent(),
	})
	awaitLoop(t, done)

	assert.Equal(t, []time.Duration{
		time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second,
		16 * time.Second, 32 * time.Second, time.Minute, time.Minute,
	}, backoff.recorded())
}

// The backoff restarts from one second only after a stream delivered an event; a stream that opens and delivers nothing
// keeps the backoff growing.
func TestNodeEventsResetTheBackoffOnlyAfterAStreamDelivered(t *testing.T) {
	task := models.TaskIDFromUUID(uuid.New())
	events := &fakeNodeEvents{answers: map[string][]openResult{"node-ana": {
		{err: errors.New("unreachable")},
		{err: errors.New("unreachable")},
		{stream: newFakeStream(io.EOF, false, outbound.NodeEvent{Seq: 1, Worktree: "ws/task-1", Payload: []byte(`{"type":"agent_start"}`)})},
	}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	backoff := &recordingSleep{count: 3, cancel: cancel}

	done := runLoop(ctx, NodeEventsConfig{
		Nodes:  &fakeCatalog{script: [][]outbound.NodeOption{{{ID: "node-ana"}}}},
		Events: events,
		Tasks:  fakeWorktreeTasks{"node-ana|ws/task-1": task},
		Sink:   &recordingSink{},
		Sleep:  backoff.sleep,
		Tick:   time.Hour,
		Logger: silent(),
	})
	awaitLoop(t, done)

	assert.Equal(t, []time.Duration{time.Second, 2 * time.Second, time.Second}, backoff.recorded())
}

// Stopping the loop ends every open stream: a stream blocked in a read is closed, so no goroutine outlives the loop.
func TestNodeEventsStopEveryStreamWhenItsContextEnds(t *testing.T) {
	stream := newFakeStream(io.EOF, true)
	events := &fakeNodeEvents{answers: map[string][]openResult{"node-ana": {{stream: stream}}}}
	ctx, cancel := context.WithCancel(context.Background())
	done := runLoop(ctx, NodeEventsConfig{
		Nodes:  &fakeCatalog{script: [][]outbound.NodeOption{{{ID: "node-ana"}}}},
		Events: events,
		Tasks:  fakeWorktreeTasks{},
		Sink:   &recordingSink{},
		Sleep:  (&recordingSleep{count: 1 << 30, cancel: cancel}).sleep,
		Tick:   time.Millisecond,
		Logger: silent(),
	})
	require.Eventually(t, func() bool { return len(events.openedNodes()) == 1 }, 5*time.Second, time.Millisecond)

	cancel()

	awaitLoop(t, done)
	stream.mu.Lock()
	defer stream.mu.Unlock()
	assert.Positive(t, stream.closes, "the blocked stream was closed on stop")
}

// The loop follows the enabled nodes: a node that is enabled later is opened, and a node that is disabled has its stream
// closed.
func TestNodeEventsFollowTheEnabledNodes(t *testing.T) {
	first := newFakeStream(io.EOF, true)
	second := newFakeStream(io.EOF, true)
	events := &fakeNodeEvents{answers: map[string][]openResult{
		"node-a": {{stream: first}},
		"node-b": {{stream: second}},
	}}
	catalog := &fakeCatalog{script: [][]outbound.NodeOption{
		{{ID: "node-a"}},
		{{ID: "node-b"}},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := runLoop(ctx, NodeEventsConfig{
		Nodes:  catalog,
		Events: events,
		Tasks:  fakeWorktreeTasks{},
		Sink:   &recordingSink{},
		Sleep:  (&recordingSleep{count: 1 << 30, cancel: cancel}).sleep,
		Tick:   5 * time.Millisecond,
		Logger: silent(),
	})

	require.Eventually(t, func() bool {
		first.mu.Lock()
		defer first.mu.Unlock()
		return first.closes > 0
	}, 5*time.Second, time.Millisecond, "the disabled node's stream is closed")
	require.Eventually(t, func() bool { return len(events.openedNodes()) >= 2 }, 5*time.Second, time.Millisecond)
	assert.Equal(t, []string{"node-a", "node-b"}, events.openedNodes()[:2])

	cancel()
	awaitLoop(t, done)
}

// The worktree index finds the active task of a node by the worktree folder the node names. It reads the tasks once per
// time to live, and again for a worktree it does not know.
func TestNodeWorktreeTasksFindsTheActiveTaskOfANodeWorktree(t *testing.T) {
	root := filepath.Join("/", "work", "worktrees")
	onA := models.Task{ID: models.TaskIDFromUUID(uuid.New()), NodeID: "node-a", WorktreePath: filepath.Join(root, "ws", "task-1")}
	onB := models.Task{ID: models.TaskIDFromUUID(uuid.New()), NodeID: "node-b", WorktreePath: filepath.Join(root, "ws", "task-1")}
	local := models.Task{ID: models.TaskIDFromUUID(uuid.New()), WorktreePath: filepath.Join(root, "ws", "local")}
	reads := 0
	now := time.Unix(0, 0)
	index := NewNodeWorktreeTasks(func(context.Context) ([]models.Task, error) {
		reads++
		return []models.Task{onA, onB, local}, nil
	}, root, func() time.Time { return now }, 2*time.Second)

	id, ok, err := index.TaskAt(context.Background(), "node-a", "ws/task-1")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, onA.ID, id)

	id, ok, err = index.TaskAt(context.Background(), "node-b", "ws/task-1")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, onB.ID, id)

	assert.Equal(t, 1, reads, "the tasks of a known worktree are read once for the lookups within the time to live")

	// A worktree the index does not know yet is looked up again: a task that started a moment ago must not be missed.
	_, ok, err = index.TaskAt(context.Background(), "node-a", "ws/other")
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, 2, reads, "an unknown worktree reads the tasks again")
}

// fakeClock is the injected clock of the tests: it moves only when a test advances it.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) current() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// An unknown worktree is remembered as unknown for the time to live: the events of a worktree no active task holds do not
// read the active tasks again for each one. Once the time to live has passed, it is looked up again.
func TestNodeWorktreeTasksRemembersAnUnknownWorktreeForItsTimeToLive(t *testing.T) {
	root := filepath.Join("/", "work", "worktrees")
	reads := 0
	clock := &fakeClock{now: time.Unix(0, 0)}
	index := NewNodeWorktreeTasks(func(context.Context) ([]models.Task, error) {
		reads++
		return nil, nil
	}, root, clock.current, 2*time.Second)

	for range 5 {
		_, ok, err := index.TaskAt(context.Background(), "node-a", "ws/ghost")
		require.NoError(t, err)
		assert.False(t, ok)
	}
	assert.Equal(t, 1, reads, "the repeated events of an unknown worktree read the active tasks once within the time to live")

	clock.advance(2 * time.Second)
	_, ok, err := index.TaskAt(context.Background(), "node-a", "ws/ghost")
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, 2, reads, "after the time to live the unknown worktree is looked up again")
}

// A task that starts after its worktree was looked up as unknown is found once that answer expires: the remembered miss
// lasts at most the time to live.
func TestNodeWorktreeTasksFindsATaskStartedAfterItsWorktreeWasUnknown(t *testing.T) {
	root := filepath.Join("/", "work", "worktrees")
	started := models.Task{ID: models.TaskIDFromUUID(uuid.New()), NodeID: "node-a", WorktreePath: filepath.Join(root, "ws", "late")}
	var active []models.Task
	clock := &fakeClock{now: time.Unix(0, 0)}
	index := NewNodeWorktreeTasks(func(context.Context) ([]models.Task, error) { return active, nil }, root, clock.current, 2*time.Second)

	_, ok, err := index.TaskAt(context.Background(), "node-a", "ws/late")
	require.NoError(t, err)
	assert.False(t, ok)

	active = []models.Task{started}
	clock.advance(time.Second)
	_, ok, err = index.TaskAt(context.Background(), "node-a", "ws/late")
	require.NoError(t, err)
	assert.False(t, ok, "within the time to live the remembered miss answers")

	clock.advance(time.Second)
	id, ok, err := index.TaskAt(context.Background(), "node-a", "ws/late")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, started.ID, id)
}

// Reading the active tasks does not hold the index: while one worktree is being looked up in the tasks, a worktree that is
// already known, and still fresh, is answered at once.
func TestNodeWorktreeTasksAnswersAKnownWorktreeWhileTheTasksAreRead(t *testing.T) {
	root := filepath.Join("/", "work", "worktrees")
	onA := models.Task{ID: models.TaskIDFromUUID(uuid.New()), NodeID: "node-a", WorktreePath: filepath.Join(root, "ws", "task-1")}
	clock := &fakeClock{now: time.Unix(0, 0)}
	var mu sync.Mutex
	blocking := false
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseReads := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseReads()
	index := NewNodeWorktreeTasks(func(context.Context) ([]models.Task, error) {
		mu.Lock()
		hold := blocking
		mu.Unlock()
		if hold {
			entered <- struct{}{}
			<-release
		}
		return []models.Task{onA}, nil
	}, root, clock.current, 2*time.Second)
	_, ok, err := index.TaskAt(context.Background(), "node-a", "ws/task-1")
	require.NoError(t, err)
	require.True(t, ok)

	mu.Lock()
	blocking = true
	mu.Unlock()
	lookup := make(chan error, 1)
	go func() {
		_, _, lookupErr := index.TaskAt(context.Background(), "node-a", "ws/unknown")
		lookup <- lookupErr
	}()
	<-entered

	answered := make(chan models.TaskID, 1)
	go func() {
		id, _, _ := index.TaskAt(context.Background(), "node-a", "ws/task-1")
		answered <- id
	}()
	select {
	case id := <-answered:
		assert.Equal(t, onA.ID, id)
	case <-time.After(5 * time.Second):
		require.FailNow(t, "a known worktree waited for the active tasks to be read")
	}
	releaseReads()
	require.NoError(t, <-lookup)
}

// A stream that stays open past the stable window restarts the backoff even though it delivered no event: a quiet stream
// that stays up is healthy, so the next wait is the first one again.
func TestNodeEventsResetTheBackoffWhenAStreamStaysOpenLong(t *testing.T) {
	clock := &fakeClock{now: time.Unix(0, 0)}
	quiet := newFakeStream(io.EOF, false)
	quiet.before = func() { clock.advance(NodeEventsStableStream + time.Second) }
	events := &fakeNodeEvents{answers: map[string][]openResult{"node-ana": {
		{err: errors.New("unreachable")},
		{err: errors.New("unreachable")},
		{stream: quiet},
	}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	backoff := &recordingSleep{count: 3, cancel: cancel}

	done := runLoop(ctx, NodeEventsConfig{
		Nodes:  &fakeCatalog{script: [][]outbound.NodeOption{{{ID: "node-ana"}}}},
		Events: events,
		Tasks:  fakeWorktreeTasks{},
		Sink:   &recordingSink{},
		Sleep:  backoff.sleep,
		Tick:   time.Hour,
		Logger: silent(),
		Now:    clock.current,
	})
	awaitLoop(t, done)

	assert.Equal(t, []time.Duration{time.Second, 2 * time.Second, time.Second}, backoff.recorded())
}

// A stream that closes quickly, with no event, does not restart the backoff: the wait keeps growing.
func TestNodeEventsKeepTheBackoffGrowingForAQuietStreamThatClosesQuickly(t *testing.T) {
	clock := &fakeClock{now: time.Unix(0, 0)}
	quiet := newFakeStream(io.EOF, false)
	quiet.before = func() { clock.advance(5 * time.Second) }
	events := &fakeNodeEvents{answers: map[string][]openResult{"node-ana": {
		{stream: quiet},
		{err: errors.New("unreachable")},
	}}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	backoff := &recordingSleep{count: 2, cancel: cancel}

	done := runLoop(ctx, NodeEventsConfig{
		Nodes:  &fakeCatalog{script: [][]outbound.NodeOption{{{ID: "node-ana"}}}},
		Events: events,
		Tasks:  fakeWorktreeTasks{},
		Sink:   &recordingSink{},
		Sleep:  backoff.sleep,
		Tick:   time.Hour,
		Logger: silent(),
		Now:    clock.current,
	})
	awaitLoop(t, done)

	assert.Equal(t, []time.Duration{time.Second, 2 * time.Second}, backoff.recorded())
}
