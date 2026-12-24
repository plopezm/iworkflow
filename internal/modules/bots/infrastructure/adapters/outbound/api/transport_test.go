package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

const testSecret = "sk-test-SECRET-value-123"

func TestRetriesTransientStatusesWithBackoffThenSucceeds(t *testing.T) {
	var attempts atomic.Int32
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch attempts.Add(1) {
		case 1:
			writeJSON(w, http.StatusTooManyRequests, `{"error":"slow down"}`)
		case 2:
			writeJSON(w, http.StatusServiceUnavailable, `{"error":"busy"}`)
		default:
			writeJSON(w, http.StatusOK, openAIAnswer)
		}
	})
	sleep := &recordingSleeper{}
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	resp, err := chatModel(t, provider, sleep.Sleep, "m").Complete(context.Background(), models.ChatRequest{})

	require.NoError(t, err)
	assert.Equal(t, "ok", resp.Text)
	assert.Equal(t, int32(3), attempts.Load())
	assert.Equal(t, []time.Duration{500 * time.Millisecond, time.Second}, sleep.waits, "bounded exponential backoff")
}

func TestGivesUpAfterThreeAttempts(t *testing.T) {
	var attempts atomic.Int32
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		writeJSON(w, http.StatusInternalServerError, `{"error":"boom"}`)
	})
	sleep := &recordingSleeper{}
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	_, err := chatModel(t, provider, sleep.Sleep, "m").Complete(context.Background(), models.ChatRequest{})

	require.Error(t, err)
	var status *berrors.ProviderStatusError
	require.ErrorAs(t, err, &status)
	assert.Equal(t, http.StatusInternalServerError, status.Status)
	assert.Equal(t, int32(3), attempts.Load())
	assert.Len(t, sleep.waits, 2)
}

func TestDoesNotRetryBadRequest(t *testing.T) {
	var attempts atomic.Int32
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		writeJSON(w, http.StatusBadRequest, `{"error":"bad model"}`)
	})
	sleep := &recordingSleeper{}
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	_, err := chatModel(t, provider, sleep.Sleep, "m").Complete(context.Background(), models.ChatRequest{})

	require.ErrorIs(t, err, berrors.ErrProviderRequest)
	var status *berrors.ProviderStatusError
	require.ErrorAs(t, err, &status)
	assert.Equal(t, http.StatusBadRequest, status.Status)
	assert.Equal(t, int32(1), attempts.Load(), "a 400 is not retried")
	assert.Empty(t, sleep.waits)
}

func TestRetryAfterIsHonouredAndCappedAt30Seconds(t *testing.T) {
	cases := []struct {
		name       string
		retryAfter string
		want       time.Duration
	}{
		{name: "seconds below the cap", retryAfter: "2", want: 2 * time.Second},
		{name: "seconds above the cap", retryAfter: "3600", want: 30 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			server := serve(t, func(w http.ResponseWriter, r *http.Request) {
				if attempts.Add(1) == 1 {
					w.Header().Set("Retry-After", tc.retryAfter)
					writeJSON(w, http.StatusTooManyRequests, `{"error":"slow down"}`)
					return
				}
				writeJSON(w, http.StatusOK, openAIAnswer)
			})
			sleep := &recordingSleeper{}
			provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

			_, err := chatModel(t, provider, sleep.Sleep, "m").Complete(context.Background(), models.ChatRequest{})

			require.NoError(t, err)
			assert.Equal(t, []time.Duration{tc.want}, sleep.waits)
		})
	}
}

func TestResponseBodyIsCapped(t *testing.T) {
	var attempts atomic.Int32
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		chunk := []byte(strings.Repeat("x", 1<<20))
		for i := 0; i < 9; i++ {
			_, _ = w.Write(chunk)
		}
	})
	sleep := &recordingSleeper{}
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	_, err := chatModel(t, provider, sleep.Sleep, "m").Complete(context.Background(), models.ChatRequest{})

	require.ErrorIs(t, err, berrors.ErrProviderResponse, "an answer over 8 MiB is refused")
	assert.Equal(t, int32(1), attempts.Load(), "an oversized answer is not retried")
}

func TestProviderMessageIsTruncated(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusBadRequest, `{"error":"`+strings.Repeat("a", 5000)+`"}`)
	})
	sleep := &recordingSleeper{}
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)

	_, err := chatModel(t, provider, sleep.Sleep, "m").Complete(context.Background(), models.ChatRequest{})

	require.Error(t, err)
	assert.Less(t, len(err.Error()), 800, "the provider message is cut, not copied whole")
	assert.Contains(t, err.Error(), "400")
}

// secretCase makes one provider answer that echoes whatever credential it was sent.
type secretCase struct {
	name     string
	provider func(t *testing.T, baseURL string) models.Provider
	// reply writes the failing answer; it gets the credential header values it received.
	reply func(w http.ResponseWriter, r *http.Request)
	// send calls the chat model and returns its error.
	send func(t *testing.T, provider models.Provider) error
}

func chatSend(t *testing.T, provider models.Provider) error {
	t.Helper()
	_, err := chatModel(t, provider, (&recordingSleeper{}).Sleep, "m").Complete(context.Background(), models.ChatRequest{})
	return err
}

func TestSecretNeverAppearsInAnyError(t *testing.T) {
	echoAuth := func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusUnauthorized, fmt.Sprintf(`{"error":"bad key %s %s"}`, r.Header.Get("Authorization"), r.Header.Get("x-api-key")))
	}
	cases := []secretCase{
		{
			name: "openai bearer echoed in a 401",
			provider: func(t *testing.T, u string) models.Provider {
				return newProvider(t, models.KindOpenAI, models.CredentialAPIKey, u+"/v1", testSecret)
			},
			reply: echoAuth,
			send:  chatSend,
		},
		{
			name: "anthropic api key echoed in a 401",
			provider: func(t *testing.T, u string) models.Provider {
				return newProvider(t, models.KindAnthropic, models.CredentialAPIKey, u, testSecret)
			},
			reply: echoAuth,
			send:  chatSend,
		},
		{
			name: "anthropic token echoed in a 500 after retries",
			provider: func(t *testing.T, u string) models.Provider {
				return newProvider(t, models.KindOpenAI, models.CredentialToken, u+"/v1", testSecret)
			},
			reply: func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusInternalServerError, fmt.Sprintf(`{"error":"%s"}`, r.Header.Get("Authorization")))
			},
			send: chatSend,
		},
		{
			name: "secret echoed JSON-escaped (quotes, backslash, html)",
			provider: func(t *testing.T, u string) models.Provider {
				return newProvider(t, models.KindOpenAI, models.CredentialAPIKey, u+"/v1", `sk-"q"\x<y>&z`)
			},
			reply: func(w http.ResponseWriter, r *http.Request) {
				escaped, _ := json.Marshal(r.Header.Get("Authorization"))
				writeJSON(w, http.StatusUnauthorized, fmt.Sprintf(`{"error":%s}`, escaped))
			},
			send: chatSend,
		},
		{
			name: "secret inside an unreadable 200 answer",
			provider: func(t *testing.T, u string) models.Provider {
				return newProvider(t, models.KindOpenAI, models.CredentialAPIKey, u+"/v1", testSecret)
			},
			reply: func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, http.StatusOK, `{"choices": oops `+r.Header.Get("Authorization"))
			},
			send: chatSend,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := serve(t, tc.reply)
			provider := tc.provider(t, server.URL)
			secret := provider.Secret()

			err := tc.send(t, provider)

			require.Error(t, err)
			assert.NotContains(t, err.Error(), secret)
			assert.NotContains(t, fmt.Sprintf("%+v", err), secret)
			assert.NotContains(t, fmt.Sprintf("%#v", err), secret)
		})
	}
}

func TestSecretNeverAppearsInNetworkErrors(t *testing.T) {
	server := serve(t, func(http.ResponseWriter, *http.Request) {})
	baseURL := server.URL
	server.Close()
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, baseURL+"/v1?key="+testSecret, testSecret)
	sleep := &recordingSleeper{}

	_, err := chatModel(t, provider, sleep.Sleep, "m").Complete(context.Background(), models.ChatRequest{})

	require.ErrorIs(t, err, berrors.ErrProviderRequest)
	assert.NotContains(t, err.Error(), testSecret, "the url.Error of net/http is not passed through")
	assert.NotContains(t, err.Error(), "key=", "the query of the base URL is not printed")
	assert.Len(t, sleep.waits, 2, "network errors are retried")
}

func TestClientTimeoutIsAnErrorWithoutSecret(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		// Read the body first: the server notices a client that went away only after the request body is consumed.
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	})
	client := &http.Client{Timeout: 100 * time.Millisecond}
	sleep := &recordingSleeper{}
	transport := api.NewTransport(client, sleep.Sleep)
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)
	chat := api.NewChatModels(fakeProviders{provider.ID(): provider}, transport)
	model, err := chat.For(context.Background(), models.ModelRef{ProviderID: "p", Model: "m"})
	require.NoError(t, err)

	_, err = model.Complete(context.Background(), models.ChatRequest{})

	require.ErrorIs(t, err, berrors.ErrProviderRequest)
	assert.NotContains(t, err.Error(), testSecret)
}

func TestCancelledContextStopsBeforeRetrying(t *testing.T) {
	var attempts atomic.Int32
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		writeJSON(w, http.StatusTooManyRequests, `{"error":"slow down"}`)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancelingSleep := func(ctx context.Context, _ time.Duration) error {
		cancel()
		return ctx.Err()
	}
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", testSecret)
	model := chatModel(t, provider, cancelingSleep, "m")

	_, err := model.Complete(ctx, models.ChatRequest{})

	require.True(t, errors.Is(err, context.Canceled), "the cancellation is honoured: %v", err)
	assert.Equal(t, int32(1), attempts.Load())
	assert.NotContains(t, err.Error(), testSecret)
}
