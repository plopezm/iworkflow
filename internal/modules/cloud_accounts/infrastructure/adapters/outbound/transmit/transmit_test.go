package transmit_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/transmit"
)

func TestTrackerSeesAWrittenRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { _, _ = io.ReadAll(r.Body) }))
	t.Cleanup(srv.Close)
	ctx, tracker := transmit.Track(context.Background())
	assert.False(t, tracker.Sent(), "nothing was sent before the request")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, strings.NewReader("x"))
	require.NoError(t, err)
	resp, err := srv.Client().Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()

	assert.True(t, tracker.Sent())
}

func TestTrackerIgnoresARequestThatNeverLeftTheClient(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	refused := "http://" + listener.Addr().String()
	require.NoError(t, listener.Close())
	ctx, tracker := transmit.Track(context.Background())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, refused, strings.NewReader("x"))
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.Error(t, err)

	assert.False(t, tracker.Sent(), "a refused connection wrote no request")
}

func TestPausedWritesDoNotCount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { _, _ = io.ReadAll(r.Body) }))
	t.Cleanup(srv.Close)
	ctx, tracker := transmit.Track(context.Background())

	resume := transmit.Pause(ctx)
	paused, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	resp, err := srv.Client().Do(paused)
	require.NoError(t, err)
	_ = resp.Body.Close()
	resume()
	assert.False(t, tracker.Sent(), "a token refresh is not the message")

	live, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	require.NoError(t, err)
	resp, err = srv.Client().Do(live)
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.True(t, tracker.Sent())
}

func TestPauseWithoutATrackerDoesNothing(t *testing.T) {
	transmit.Pause(context.Background())()
}

func TestUnknownWrapsTheSentinelAndKeepsTheCause(t *testing.T) {
	err := transmit.Unknown(context.Background(), "the reply is missing")

	assert.ErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
	assert.ErrorContains(t, err, "the reply is missing")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = transmit.Unknown(ctx, "the request stopped")
	assert.ErrorIs(t, err, cerrors.ErrSendOutcomeUnknown)
	assert.ErrorIs(t, err, context.Canceled, "a stopped context stays reachable for the caller")
}
