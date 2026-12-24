package relayproto_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

// streamOf serves frames written by write on the event route and returns the master's stream of it.
func streamOf(t *testing.T, write func(w http.ResponseWriter)) *relayproto.EventStream {
	t.Helper()
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	url := startEventNode(t, master, node, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		write(w)
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	stream, err := relayproto.OpenEvents(ctx, relayproto.NewClient(master, node.Fingerprint), url, relayproto.EventIdleTimeout)
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })
	return stream
}

// A frame of another kind on the event stream is refused, not taken for an event.
func TestEventStreamRefusesAFrameOfAnotherKind(t *testing.T) {
	stream := streamOf(t, func(w http.ResponseWriter) {
		assert.NoError(t, relayproto.WriteFrame(w, relayproto.FrameOutput, []byte("terminal bytes")))
	})

	_, err := stream.Next()

	assert.ErrorIs(t, err, relayproto.ErrBadStreamFrame)
}

// An event whose payload is not JSON is an error for the master, and it is not mistaken for the end of the stream.
func TestEventStreamReportsAnUndecodablePayload(t *testing.T) {
	stream := streamOf(t, func(w http.ResponseWriter) {
		assert.NoError(t, relayproto.WriteFrame(w, relayproto.FrameEvent, []byte(`{"seq":`)))
	})

	_, err := stream.Next()

	require.Error(t, err)
	assert.ErrorContains(t, err, "decode an event")
	assert.False(t, errors.Is(err, io.EOF))
}

// A stream that ends inside a frame is an unexpected end, so the master can tell it from a node that closed cleanly.
func TestEventStreamReportsATruncatedFrame(t *testing.T) {
	stream := streamOf(t, func(w http.ResponseWriter) {
		var frame bytes.Buffer
		assert.NoError(t, relayproto.WriteFrame(&frame, relayproto.FrameEvent, []byte(strings.Repeat("x", 20))))
		_, _ = w.Write(frame.Bytes()[:8]) // the header and three bytes of a 20-byte payload
	})

	_, err := stream.Next()

	assert.ErrorIs(t, err, io.ErrUnexpectedEOF)
}

// A peer that does not speak HTTP/2 is refused: the stream is not usable with another protocol.
func TestOpenEventsRefusesANonHTTP2Peer(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	srv.TLS = relayproto.ServerTLS(node, master.Fingerprint)
	srv.TLS.NextProtos = []string{"http/1.1"}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	_, err := relayproto.OpenEvents(ctx, relayproto.NewClient(master, node.Fingerprint), srv.URL, relayproto.EventIdleTimeout)

	assert.ErrorIs(t, err, relayproto.ErrNotHTTP2)
}

// A node that answers the event route with an error reports its status and code, and no stream is opened.
func TestOpenEventsReportsANonOKAnswer(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")
	url := startEventNode(t, master, node, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"code":"unavailable","message":"node is busy"}`, http.StatusServiceUnavailable)
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	stream, err := relayproto.OpenEvents(ctx, relayproto.NewClient(master, node.Fingerprint), url, relayproto.EventIdleTimeout)

	assert.Nil(t, stream)
	var remote *relayproto.RemoteError
	require.ErrorAs(t, err, &remote)
	assert.Equal(t, http.StatusServiceUnavailable, remote.Status)
}

// An idle time that is not positive would make every stream fail at once, so it is refused before the request.
func TestOpenEventsRequiresAPositiveIdleTime(t *testing.T) {
	master, node := newIdentity(t, "master"), newIdentity(t, "node")

	_, err := relayproto.OpenEvents(context.Background(), relayproto.NewClient(master, node.Fingerprint), "https://127.0.0.1:1", 0)

	assert.ErrorContains(t, err, "must be positive")
}
