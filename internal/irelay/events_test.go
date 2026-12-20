package irelay

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	srv := httptest.NewUnstartedServer(NewHandlerWithEvents(node, testRoots(t), DefaultLimits(), discardLogger(), hub))
	srv.EnableHTTP2 = true
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL, relayproto.NewClient(master, node.Fingerprint)
}

// The master receives the events published after its stream is open, in the order they were published, with their
// fields intact.
func TestEventStreamDeliversPublishedEventsInOrder(t *testing.T) {
	hub := NewEventHub()
	url, client := startEventsNode(t, hub)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	stream, err := relayproto.OpenEvents(ctx, client, url)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck // the test ends here either way

	hub.Publish(relayproto.Event{Kind: "hook", Task: "ws/task-1", Payload: []byte(`{"event":"PreToolUse"}`)})
	hub.Publish(relayproto.Event{Kind: "notification", Task: "ws/task-1", Payload: []byte(`{"text":"needs input"}`)})

	first, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, relayproto.Event{Kind: "hook", Task: "ws/task-1", Payload: []byte(`{"event":"PreToolUse"}`)}, first)
	second, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, "notification", second.Kind)
	assert.JSONEq(t, `{"text":"needs input"}`, string(second.Payload))
}

// A master that closes its stream releases the subscription on the node, so a gone master leaves nothing behind.
func TestEventStreamReleasesItsSubscriptionWhenTheMasterCloses(t *testing.T) {
	hub := NewEventHub()
	url, client := startEventsNode(t, hub)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	stream, err := relayproto.OpenEvents(ctx, client, url)
	require.NoError(t, err)
	require.Equal(t, 1, hub.Subscribers())
	require.NoError(t, stream.Close())
	require.Eventually(t, func() bool { return hub.Subscribers() == 0 }, 10*time.Second, 10*time.Millisecond)
}

// A subscriber that does not read never blocks the producer: the events it cannot take are dropped and counted, so a
// slow master cannot stall a hook of the agent running on the node.
func TestEventHubNeverBlocksOnASlowSubscriber(t *testing.T) {
	hub := NewEventHub()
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

// The events route is behind the protocol version check, like every other route.
func TestEventStreamRefusesAnotherProtocolVersion(t *testing.T) {
	url, client := startEventsNode(t, NewEventHub())
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+relayproto.EventsPath, http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Relay-Protocol-Version", strconv.Itoa(relayproto.ProtocolVersion+1))
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close() //nolint:errcheck // read-only body
	_, _ = io.Copy(io.Discard, resp.Body)
	assert.Equal(t, http.StatusUpgradeRequired, resp.StatusCode)
}
