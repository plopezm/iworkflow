package irelay

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
)

// startEventsNode serves the events route of hub over mutual TLS, pinned to master, and returns its URL and the client
// of the master.
func startEventsNode(t *testing.T, hub *EventHub) (string, *http.Client) {
	t.Helper()
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	handler, err := NewHandler(node, testRoots(t), DefaultLimits(), hub, discardLogger())
	require.NoError(t, err)
	srv := httptest.NewUnstartedServer(handler)
	srv.EnableHTTP2 = true
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL, relayproto.NewClient(master, node.Fingerprint)
}

// The master receives the events published after its stream is open, in the order they were published, with their
// fields and sequence numbers intact.
func TestEventStreamDeliversPublishedEventsInOrder(t *testing.T) {
	hub := NewEventHub(discardLogger())
	url, client := startEventsNode(t, hub)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	stream, err := relayproto.OpenEvents(ctx, client, url, relayproto.EventIdleTimeout)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck // the test ends here either way

	hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/task-1", Payload: []byte(`{"event":"PreToolUse"}`)})
	hub.Publish(relayproto.Event{Kind: "notification", Task: "ws/task-1", Payload: []byte(`{"text":"needs input"}`)})

	first, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, relayproto.Event{Seq: 1, Kind: "hook", Task: "ws/task-1", Payload: []byte(`{"event":"PreToolUse"}`)}, first)
	second, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, uint64(2), second.Seq)
	assert.Equal(t, "notification", second.Kind)
	assert.JSONEq(t, `{"text":"needs input"}`, string(second.Payload))
	assert.Zero(t, second.Missed, "consecutive events have no gap")
}

// A master that closes its stream releases the subscription on the node, so a gone master leaves nothing behind.
func TestEventStreamReleasesItsSubscriptionWhenTheMasterCloses(t *testing.T) {
	hub := NewEventHub(discardLogger())
	url, client := startEventsNode(t, hub)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	stream, err := relayproto.OpenEvents(ctx, client, url, relayproto.EventIdleTimeout)
	require.NoError(t, err)
	require.Equal(t, 1, hub.Subscribers())
	require.NoError(t, stream.Close())
	require.Eventually(t, func() bool { return hub.Subscribers() == 0 }, 10*time.Second, 10*time.Millisecond)
}

// A subscriber that does not read never blocks the producer: the events it cannot take are dropped and counted, so a
// slow master cannot stall a hook of the agent running on the node.
func TestEventHubNeverBlocksOnASlowSubscriber(t *testing.T) {
	hub := NewEventHub(discardLogger())
	_, cancel := hub.Subscribe()
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 1000 {
			hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t"})
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		require.Fail(t, "publishing blocked on a subscriber that does not read")
	}
	assert.Positive(t, hub.Dropped(), "the events that did not fit are counted")
}

// blockingWriter is a log sink that does not return until release is closed. It announces each write on entered, when
// the test asks for it, so the test knows the sink holds a line.
type blockingWriter struct {
	release <-chan struct{}
	entered chan<- struct{}
}

func (w blockingWriter) Write(p []byte) (int, error) {
	select {
	case w.entered <- struct{}{}:
	default:
	}
	<-w.release
	return len(p), nil
}

// A log sink that blocks must not hold up Publish: the agent whose hook produced the event is not stalled by the node's
// log. Cleanups run last in first out, so the sink is released before the subscription is cancelled, which needs the
// hub's lock that a blocked Publish would hold.
func TestPublishReturnsWhileTheLogSinkBlocks(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	hub := NewEventHub(slog.New(slog.NewTextHandler(blockingWriter{release: release}, nil)))
	_, cancel := hub.Subscribe()
	t.Cleanup(cancel)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range eventBuffer + 5 {
			hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t"})
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		require.Fail(t, "Publish waited on a log sink that blocks")
	}
	assert.Equal(t, int64(5), hub.Dropped())
}

// Every published event gets the next sequence number of the node, whether or not a subscriber takes it.
func TestPublishNumbersEveryEventInOrder(t *testing.T) {
	hub := NewEventHub(discardLogger())
	events, cancel := hub.Subscribe()
	defer cancel()

	hub.Publish(relayproto.Event{Kind: "hook"})
	hub.Publish(relayproto.Event{Kind: "hook"})

	assert.Equal(t, uint64(1), (<-events).Seq)
	assert.Equal(t, uint64(2), (<-events).Seq)
}

// Drops are logged once while they keep coming: a subscriber that does not read produces one line, not one per event.
// Publish only records the drops; the stream that observes them flushes the line.
func TestDroppedEventsAreLoggedOncePerInterval(t *testing.T) {
	var logs bytes.Buffer
	hub := NewEventHub(slog.New(slog.NewTextHandler(&logs, nil)))
	_, cancel := hub.Subscribe()
	defer cancel()

	for range 300 {
		hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t"})
	}
	hub.flushDropLog()
	hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t"})
	hub.flushDropLog()

	assert.Equal(t, int64(300-eventBuffer+1), hub.Dropped())
	assert.Equal(t, 1, strings.Count(logs.String(), "relay events dropped"), "logs:\n%s", logs.String())
}

// lockedBuffer is a log sink the test can read while a stream writes to it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// A drop on a live stream is logged by that stream before the master receives the next event, so the log shows the gap
// as it happens.
func TestDropsOnALiveStreamAreLogged(t *testing.T) {
	logs := &lockedBuffer{}
	hub := NewEventHub(slog.New(slog.NewTextHandler(logs, nil)))
	url, client := startEventsNode(t, hub)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stream, err := relayproto.OpenEvents(ctx, client, url, relayproto.EventIdleTimeout)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck // the test ends here either way
	require.Equal(t, 1, hub.Subscribers())

	tooLarge := json.RawMessage(strconv.Quote(strings.Repeat("a", relayproto.MaxFramePayload)))
	hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t", Payload: []byte(`{"n":1}`)})
	hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t", Payload: tooLarge})
	hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t", Payload: []byte(`{"n":3}`)})

	_, err = stream.Next()
	require.NoError(t, err)
	third, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, uint64(1), third.Missed)
	assert.Contains(t, logs.String(), "relay events dropped")
	assert.Contains(t, logs.String(), "seq=2")
}

// While a log line is blocked in the sink, Publish and Subscribers still answer: neither the subscription lock nor the
// drop lock is held while the line is written.
func TestPublishAndSubscribersAnswerWhileTheLogSinkBlocks(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	flushing := make(chan struct{})
	t.Cleanup(func() {
		close(release)
		<-flushing
	})
	hub := NewEventHub(slog.New(slog.NewTextHandler(blockingWriter{release: release, entered: entered}, nil)))
	_, cancel := hub.Subscribe()
	t.Cleanup(cancel)
	for range eventBuffer + 1 {
		hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t"})
	}
	go func() {
		defer close(flushing)
		hub.flushDropLog()
	}()
	require.Eventually(t, func() bool {
		select {
		case <-entered:
			return true
		default:
			return false
		}
	}, 5*time.Second, time.Millisecond, "the flush never reached the sink")

	answered := make(chan int, 1)
	go func() {
		hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t"})
		answered <- hub.Subscribers()
	}()
	select {
	case n := <-answered:
		assert.Equal(t, 1, n)
	case <-time.After(5 * time.Second):
		require.Fail(t, "Publish or Subscribers waited on a log line that blocks")
	}
}

// An event that cannot be framed (too large, or a payload that is not JSON) is dropped and counted, and the stream goes
// on. The master sees the gap as Missed on the next event it receives.
func TestUnframeableEventsAreDroppedAndTheMasterSeesTheGap(t *testing.T) {
	hub := NewEventHub(discardLogger())
	url, client := startEventsNode(t, hub)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stream, err := relayproto.OpenEvents(ctx, client, url, relayproto.EventIdleTimeout)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck // the test ends here either way
	require.Equal(t, 1, hub.Subscribers())

	tooLarge := json.RawMessage(strconv.Quote(strings.Repeat("a", relayproto.MaxFramePayload)))
	hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t", Payload: []byte(`{"n":1}`)})
	hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t", Payload: tooLarge})
	hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t", Payload: []byte("{not json")})
	hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t", Payload: []byte(`{"n":4}`)})

	first, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, uint64(1), first.Seq)
	second, err := stream.Next()
	require.NoError(t, err)
	assert.JSONEq(t, `{"n":4}`, string(second.Payload))
	assert.Equal(t, uint64(4), second.Seq)
	assert.Equal(t, uint64(2), second.Missed, "seq 2 and 3 were dropped")
	assert.Equal(t, int64(2), hub.Dropped())
}

// A master that stops reading must not hold the node's writer forever: the write deadline ends the stream, and the
// subscription with it.
func TestStalledMasterEndsItsSubscription(t *testing.T) {
	hub := NewEventHub(discardLogger())
	hub.writeTimeout = 300 * time.Millisecond
	url, client := startEventsNode(t, hub)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stream, err := relayproto.OpenEvents(ctx, client, url, relayproto.EventIdleTimeout)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck // the test ends here either way

	// The master never calls Next. Events are paced so the node's writes fill the flow-control window and block.
	payload := json.RawMessage(strconv.Quote(strings.Repeat("a", 60000)))
	for i := 0; i < 2000 && hub.Subscribers() > 0; i++ {
		hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/t", Payload: payload})
		time.Sleep(time.Millisecond)
	}

	assert.Eventually(t, func() bool { return hub.Subscribers() == 0 }, 5*time.Second, 10*time.Millisecond,
		"a master that stops reading must not keep the node's writer blocked")
}

// Heartbeats keep a quiet master's stream alive: the node sends nothing for longer than the master's idle time, and the
// master still waits for the next event instead of giving up.
func TestHeartbeatKeepsAQuietStreamAlive(t *testing.T) {
	hub := NewEventHub(discardLogger())
	hub.heartbeat = 20 * time.Millisecond
	url, client := startEventsNode(t, hub)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stream, err := relayproto.OpenEvents(ctx, client, url, 200*time.Millisecond)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck // the test ends here either way

	type result struct {
		event relayproto.Event
		err   error
	}
	got := make(chan result, 1)
	go func() {
		event, err := stream.Next()
		got <- result{event, err}
	}()
	select {
	case r := <-got:
		require.Failf(t, "Next returned before any event", "event %+v, err %v", r.event, r.err)
	case <-time.After(700 * time.Millisecond):
	}

	hub.Publish(relayproto.Event{Kind: "notification", Task: "ws/t"})
	select {
	case r := <-got:
		require.NoError(t, r.err)
		assert.Equal(t, "notification", r.event.Kind)
	case <-time.After(5 * time.Second):
		require.Fail(t, "the published event did not reach the master")
	}
}

// The events route is behind the protocol version check, like every other route.
func TestEventStreamRefusesAnotherProtocolVersion(t *testing.T) {
	url, client := startEventsNode(t, NewEventHub(discardLogger()))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+relayproto.EventsPath, http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Relay-Protocol-Version", strconv.Itoa(relayproto.ProtocolVersion+1))
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck // read-only body
	_, _ = io.Copy(io.Discard, resp.Body)
	assert.Equal(t, http.StatusUpgradeRequired, resp.StatusCode)
}

// The producer's events reach the master through the same listener cmd/irelay serves: the hub the node was started with
// is the one the event stream reads from.
func TestEventsPublishedToTheServedHubReachTheMaster(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node-1")
	hub := NewEventHub(discardLogger())
	url, stop := startNodeWithHub(t, node, master.Fingerprint, testRoots(t), DefaultLimits(), hub)
	defer func() { require.NoError(t, stop()) }()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	stream, err := relayproto.OpenEvents(ctx, relayproto.NewClient(master, node.Fingerprint), url, relayproto.EventIdleTimeout)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck // the test ends here either way
	require.Eventually(t, func() bool { return hub.Subscribers() == 1 }, 5*time.Second, 5*time.Millisecond)

	hub.Publish(relayproto.Event{Kind: "notification", Task: "ws/task-1", Payload: []byte(`{"text":"done"}`)})

	event, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, "notification", event.Kind)
	assert.Equal(t, "ws/task-1", event.Task)
}
