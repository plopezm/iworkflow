package api_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
)

// received is what the redirect target got from the client.
type received struct {
	apiKey        string
	authorization string
	body          string
}

// redirectTarget records every request it receives. A correct client never sends it one.
type redirectTarget struct {
	mu   sync.Mutex
	seen []received
}

func (r *redirectTarget) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.seen = append(r.seen, received{
		apiKey:        req.Header.Get("x-api-key"),
		authorization: req.Header.Get("Authorization"),
		body:          string(body),
	})
	r.mu.Unlock()
	writeJSON(w, http.StatusOK, openAIAnswer)
}

func (r *redirectTarget) requests() []received {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]received(nil), r.seen...)
}

// redirectTo answers every request with the status and a Location built from the request URI.
func redirectTo(status int, location func(requestURI string) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Location", location(r.URL.RequestURI()))
		w.WriteHeader(status)
	}
}

// otherHost is the target's URL on the host name localhost, so the redirect changes host (the source is 127.0.0.1).
func otherHost(targetURL string) string {
	return strings.Replace(targetURL, "127.0.0.1", "localhost", 1)
}

// chatWithClient runs one Complete over the given HTTP client and returns its error.
func chatWithClient(t *testing.T, provider models.Provider, client *http.Client, sleep api.Sleeper) error {
	t.Helper()
	chat := api.NewChatModels(fakeProviders{provider.ID(): provider}, api.NewTransport(client, sleep))
	model, err := chat.For(context.Background(), models.ModelRef{ProviderID: provider.ID(), Model: "m"})
	require.NoError(t, err)
	_, err = model.Complete(context.Background(), models.ChatRequest{})
	return err
}

// embedWithClient runs one Embed over the given HTTP client and returns its error.
func embedWithClient(t *testing.T, provider models.Provider, client *http.Client, sleep api.Sleeper) error {
	t.Helper()
	embedders := api.NewEmbedders(fakeProviders{provider.ID(): provider}, api.NewTransport(client, sleep))
	model, err := embedders.For(context.Background(), models.ModelRef{ProviderID: provider.ID(), Model: "e"})
	require.NoError(t, err)
	_, err = model.Embed(context.Background(), []string{"hello"})
	return err
}

// assertRedirectRefused checks that the redirect surfaced as a status error and reached nobody.
func assertRedirectRefused(t *testing.T, err error, status int, target *redirectTarget) {
	t.Helper()
	for _, got := range target.requests() {
		assert.Empty(t, got.apiKey, "the redirect target must not receive the x-api-key header")
		assert.Empty(t, got.authorization, "the redirect target must not receive the Authorization header")
		assert.Empty(t, got.body, "the redirect target must not receive the request body")
	}
	assert.Empty(t, target.requests(), "the redirect target must not be contacted at all")
	require.Error(t, err)
	var statusErr *berrors.ProviderStatusError
	require.ErrorAs(t, err, &statusErr, "a redirect is returned as a provider status error: %v", err)
	assert.Equal(t, status, statusErr.Status)
	require.ErrorIs(t, err, berrors.ErrProviderRequest)
}

func TestRedirectsToAnotherHostAreNeverFollowed(t *testing.T) {
	providers := []struct {
		name  string
		build func(t *testing.T, baseURL string) models.Provider
	}{
		{name: "openai api key", build: func(t *testing.T, u string) models.Provider {
			return newProvider(t, models.KindOpenAI, models.CredentialAPIKey, u+"/v1", testSecret)
		}},
		{name: "anthropic api key", build: func(t *testing.T, u string) models.Provider {
			return newProvider(t, models.KindAnthropic, models.CredentialAPIKey, u, testSecret)
		}},
		{name: "anthropic token", build: func(t *testing.T, u string) models.Provider {
			return newProvider(t, models.KindOpenAI, models.CredentialToken, u+"/v1", testSecret)
		}},
	}
	for _, p := range providers {
		for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
			t.Run(fmt.Sprintf("%s answers %d", p.name, status), func(t *testing.T) {
				target := &redirectTarget{}
				targetServer := serve(t, target.ServeHTTP)
				source := serve(t, redirectTo(status, func(uri string) string { return otherHost(targetServer.URL) + uri }))
				provider := p.build(t, source.URL)
				sleep := &recordingSleeper{}

				err := chatWithClient(t, provider, &http.Client{Timeout: 5 * time.Second}, sleep.Sleep)

				assertRedirectRefused(t, err, status, target)
				assert.Empty(t, sleep.waits, "a redirect is not retried")
			})
		}
	}
}

func TestOpenAIEmbeddingsRedirectToAnotherHostIsNeverFollowed(t *testing.T) {
	target := &redirectTarget{}
	targetServer := serve(t, target.ServeHTTP)
	source := serve(t, redirectTo(http.StatusTemporaryRedirect, func(uri string) string { return otherHost(targetServer.URL) + uri }))
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, source.URL+"/v1", testSecret)

	err := embedWithClient(t, provider, &http.Client{Timeout: 5 * time.Second}, (&recordingSleeper{}).Sleep)

	assertRedirectRefused(t, err, http.StatusTemporaryRedirect, target)
}

func TestSameHostRedirectIsNotFollowedEither(t *testing.T) {
	var elsewhere atomic.Int32
	source := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			elsewhere.Add(1)
			writeJSON(w, http.StatusOK, openAIAnswer)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, source.URL+"/v1", testSecret)

	err := chatWithClient(t, provider, &http.Client{Timeout: 5 * time.Second}, (&recordingSleeper{}).Sleep)

	var statusErr *berrors.ProviderStatusError
	require.ErrorAs(t, err, &statusErr)
	assert.Equal(t, http.StatusTemporaryRedirect, statusErr.Status)
	assert.Equal(t, int32(0), elsewhere.Load(), "a redirect on the same host is not followed")
}

func TestInjectedClientRedirectPolicyCannotReenableFollowing(t *testing.T) {
	target := &redirectTarget{}
	targetServer := serve(t, target.ServeHTTP)
	source := serve(t, redirectTo(http.StatusTemporaryRedirect, func(uri string) string { return otherHost(targetServer.URL) + uri }))
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, source.URL+"/v1", testSecret)
	client := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return nil },
	}

	err := chatWithClient(t, provider, client, (&recordingSleeper{}).Sleep)

	assertRedirectRefused(t, err, http.StatusTemporaryRedirect, target)
}

func TestTransportDoesNotMutateTheCallersClient(t *testing.T) {
	client := &http.Client{Timeout: time.Second}

	_ = api.NewTransport(client, nil)

	assert.Nil(t, client.CheckRedirect, "the caller's client keeps its own redirect policy")
}
