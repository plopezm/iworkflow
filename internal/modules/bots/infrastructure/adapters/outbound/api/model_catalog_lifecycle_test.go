package api_test

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
)

// The listing of a provider is shared by the callers that ask for it at once, and a failed one is never kept as a success. A
// caller that gives up leaves the others with their listing.

func TestCanceledCallerDoesNotFailTheSharedListing(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	closeRelease := func() { once.Do(func() { close(release) }) }
	var hits atomic.Int32
	server := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		<-release
		writeJSON(w, http.StatusOK, `{"data":[{"id":"llama3"}]}`)
	})
	t.Cleanup(closeRelease)
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	canceled, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		_, err := catalog.Models(canceled, provider)
		first <- err
	}()
	require.Eventually(t, func() bool { return hits.Load() == 1 }, 5*time.Second, 5*time.Millisecond)

	type answer struct {
		ids []string
		err error
	}
	second := make(chan answer, 1)
	go func() {
		ids, err := catalog.Models(context.Background(), provider)
		second <- answer{ids: ids, err: err}
	}()
	time.Sleep(100 * time.Millisecond) // the second caller joins the listing the first one started
	cancel()
	require.Error(t, <-first, "the canceled caller gets its own error")
	closeRelease()

	got := <-second
	require.NoError(t, got.err, "a caller that gave up must not fail the listing the others share")
	assert.Equal(t, []string{"llama3"}, got.ids)
	assert.Equal(t, int32(1), hits.Load(), "the shared listing asks the provider once")
}

func TestFailedListingIsNotKeptAsASuccess(t *testing.T) {
	var hits atomic.Int32
	server := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			writeJSON(w, http.StatusUnauthorized, `{"error":"no key"}`)
			return
		}
		writeJSON(w, http.StatusOK, `{"data":[{"id":"llama3"}]}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	_, err := catalog.Models(context.Background(), provider)
	require.Error(t, err)
	ids, err := catalog.Models(context.Background(), provider)

	require.NoError(t, err, "the next render asks again instead of replaying the failure")
	assert.Equal(t, []string{"llama3"}, ids)
	assert.Equal(t, int32(2), hits.Load())
}

// A claude-code provider has no models endpoint: its aliases are its listing, so a refresh asks no one and keeps them.
func TestRefreshOfClaudeCodeIsItsAliasesWithoutAsking(t *testing.T) {
	var hits atomic.Int32
	server := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		writeJSON(w, http.StatusOK, `{"data":[{"id":"llama3"}]}`)
	})
	provider, err := models.NewProvider("claude", "Claude Code", models.KindClaudeCode, models.CredentialNone, server.URL, "")
	require.NoError(t, err)
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	ids, err := catalog.Refresh(context.Background(), provider)

	require.NoError(t, err)
	assert.NotEmpty(t, ids, "the aliases are the listing")
	assert.Equal(t, int32(0), hits.Load(), "the claude-code listing never asks an endpoint")
}

func TestRefreshedListingIsServedWithoutAskingAgain(t *testing.T) {
	var hits atomic.Int32
	server := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		writeJSON(w, http.StatusOK, `{"data":[{"id":"llama3"}]}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	ids, err := catalog.Refresh(context.Background(), provider)
	require.NoError(t, err)
	assert.Equal(t, []string{"llama3"}, ids)

	cached, ok := catalog.Cached(provider)
	assert.True(t, ok, "a refreshed listing is at hand for the form")
	assert.Equal(t, []string{"llama3"}, cached)
	_, err = catalog.Models(context.Background(), provider)
	require.NoError(t, err)
	assert.Equal(t, int32(1), hits.Load())
}

func TestChangedProviderDropsItsListing(t *testing.T) {
	server := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, `{"data":[{"id":"llama3"}]}`)
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")
	_, err := catalog.Refresh(context.Background(), provider)
	require.NoError(t, err)

	catalog.Invalidate(provider.ID())

	_, ok := catalog.Cached(provider)
	assert.False(t, ok, "the listing of a changed or deleted provider is not served")
}

func TestListingThatFinishesAfterAChangeIsNotStored(t *testing.T) {
	release := make(chan struct{})
	var once sync.Once
	closeRelease := func() { once.Do(func() { close(release) }) }
	var hits atomic.Int32
	server := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		<-release
		writeJSON(w, http.StatusOK, `{"data":[{"id":"old-model"}]}`)
	})
	t.Cleanup(closeRelease)
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	done := make(chan error, 1)
	go func() {
		_, err := catalog.Models(context.Background(), provider)
		done <- err
	}()
	require.Eventually(t, func() bool { return hits.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
	catalog.Invalidate(provider.ID())
	closeRelease()
	require.NoError(t, <-done)

	_, ok := catalog.Cached(provider)
	assert.False(t, ok, "a listing started before the provider changed must not be stored for it")
}

func TestCloseCancelsTheListingsAndRefusesNewOnes(t *testing.T) {
	var hits atomic.Int32
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-r.Context().Done()
	})
	provider := newProvider(t, models.KindOpenAI, models.CredentialAPIKey, server.URL+"/v1", "")
	catalog := api.NewModelCatalog(api.NewTransport(server.Client(), (&recordingSleeper{}).Sleep), "")

	done := make(chan error, 1)
	go func() {
		_, err := catalog.Models(context.Background(), provider)
		done <- err
	}()
	require.Eventually(t, func() bool { return hits.Load() == 1 }, 5*time.Second, 5*time.Millisecond)

	closed := make(chan struct{})
	go func() {
		catalog.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Close waits for the listings it started, and cancels them")
	}
	require.Error(t, <-done)
	_, err := catalog.Models(context.Background(), provider)
	require.Error(t, err, "a closed catalog starts no listing")
}
