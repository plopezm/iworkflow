package api_test

import (
	"context"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// TestDialTimeoutIsRetriedUpToThreeAttempts: the request never left, so a dial timeout is a retryable failure.
func TestDialTimeoutIsRetriedUpToThreeAttempts(t *testing.T) {
	var dials atomic.Int32
	client := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				dials.Add(1)
				return nil, &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}
			},
		},
	}
	sleep := &recordingSleeper{}
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, "http://dial.test/v1", testSecret)

	err := chatWithClient(t, provider, client, sleep.Sleep)

	require.ErrorIs(t, err, berrors.ErrProviderRequest)
	assert.Equal(t, int32(3), dials.Load(), "a dial timeout is tried three times")
	assert.Len(t, sleep.waits, 2, "two backoffs between three attempts")
	assert.NotContains(t, err.Error(), testSecret)
}

// TestTimeoutAfterConnectingIsTriedOnce: a server that accepts the call and hangs, without reading the body, may still
// be working on it, so the timeout is not retried.
func TestTimeoutAfterConnectingIsTriedOnce(t *testing.T) {
	var attempts atomic.Int32
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	})
	sleep := &recordingSleeper{}
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	err := chatWithClient(t, provider, &http.Client{Timeout: 100 * time.Millisecond}, sleep.Sleep)

	require.ErrorIs(t, err, berrors.ErrProviderRequest)
	assert.Equal(t, int32(1), attempts.Load(), "a hanging server is tried once")
	assert.Empty(t, sleep.waits, "a timeout after connecting is not retried after a backoff either")
	assert.NotContains(t, err.Error(), testSecret)
}
