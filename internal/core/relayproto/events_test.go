package relayproto_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"iworkflow/internal/core/relayproto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// startEventNode serves handler the way a node serves its event stream: h2, mutual TLS, and only the pinned master.
func startEventNode(t *testing.T, master relayproto.Identity, node relayproto.Identity, handler http.Handler) string {
	t.Helper()
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv.URL
}

// A node that answers and then says nothing is a dead node to the master: Next gives up after the idle time instead
// of waiting forever.
func TestEventStreamGivesUpOnAStalledNode(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	url := startEventNode(t, master, node, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stream, err := relayproto.OpenEvents(ctx, relayproto.NewClient(master, node.Fingerprint), url, 150*time.Millisecond)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck // the test ends here either way

	started := time.Now()
	_, err = stream.Next()

	assert.ErrorIs(t, err, relayproto.ErrEventStreamIdle)
	assert.Less(t, time.Since(started), 10*time.Second)
}

// Heartbeats are not events, but they keep a quiet stream alive: a node that heartbeats for longer than the idle time
// is still there, and the next real event is delivered.
func TestEventStreamStaysOpenWhileTheNodeHeartbeats(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	url := startEventNode(t, master, node, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		rc := http.NewResponseController(w)
		_ = rc.Flush()
		for range 30 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
			_ = relayproto.WriteFrame(w, relayproto.FrameHeartbeat, nil)
			_ = rc.Flush()
		}
		_ = relayproto.WriteFrame(w, relayproto.FrameEvent, []byte(`{"seq":1,"kind":"hook","task":"ws/t","payload":{}}`))
		_ = rc.Flush()
		<-r.Context().Done()
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stream, err := relayproto.OpenEvents(ctx, relayproto.NewClient(master, node.Fingerprint), url, 150*time.Millisecond)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck // the test ends here either way

	event, err := stream.Next()

	require.NoError(t, err, "heartbeats keep the stream alive past the idle time")
	assert.Equal(t, "hook", event.Kind)
	assert.Equal(t, uint64(1), event.Seq)
}
