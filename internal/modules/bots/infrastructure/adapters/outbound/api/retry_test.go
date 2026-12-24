package api_test

import (
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

func TestClientTimeoutIsNotRetried(t *testing.T) {
	var attempts atomic.Int32
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	sleep := &recordingSleeper{}
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	err := chatWithClient(t, provider, &http.Client{Timeout: 100 * time.Millisecond}, sleep.Sleep)

	require.ErrorIs(t, err, berrors.ErrProviderRequest)
	assert.Equal(t, int32(1), attempts.Load(), "a client-side timeout is a single attempt, not three")
	assert.Empty(t, sleep.waits, "a timeout is not retried after a backoff either")
	assert.NotContains(t, err.Error(), testSecret)
}
