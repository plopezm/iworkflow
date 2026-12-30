package background_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
	"iworkflow/internal/modules/bots/infrastructure/background"
)

// fakeProviders is the provider source of the preloader: the providers it lists and the ids it was asked for.
type fakeProviders struct {
	mu        sync.Mutex
	providers []models.Provider
	asked     []string
}

func (f *fakeProviders) ListProviders(context.Context) ([]models.Provider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]models.Provider(nil), f.providers...), nil
}

func (f *fakeProviders) GetProvider(_ context.Context, id string) (models.Provider, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, id)
	for _, provider := range f.providers {
		if provider.ID() == id {
			return provider, nil
		}
	}
	return models.Provider{}, berrors.ErrProviderNotFound
}

func (f *fakeProviders) askedFor(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, asked := range f.asked {
		if asked == id {
			return true
		}
	}
	return false
}

// fakeListings records the providers whose listing was refreshed.
type fakeListings struct {
	mu        sync.Mutex
	refreshed []string
}

func (f *fakeListings) Refresh(ctx context.Context, provider models.Provider) ([]string, error) {
	f.mu.Lock()
	f.refreshed = append(f.refreshed, provider.ID())
	f.mu.Unlock()
	if provider.ID() == "blocked" {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return []string{"llama3"}, nil
}

func (f *fakeListings) count(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, refreshed := range f.refreshed {
		if refreshed == id {
			n++
		}
	}
	return n
}

func newProvider(t *testing.T, id string) models.Provider {
	t.Helper()
	provider, err := models.NewProvider(id, "P "+id, models.KindOpenAI, models.CredentialAPIKey, "https://api.example.com/v1", "sk")
	require.NoError(t, err)
	return provider
}

// startPreloader runs the preloader until the test ends and returns the channel Run's result arrives on.
func startPreloader(t *testing.T, providers *fakeProviders, listings *fakeListings) (*background.ModelPreloader, <-chan error) {
	t.Helper()
	preloader := background.NewModelPreloader(providers, listings, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- preloader.Run(ctx) }()
	t.Cleanup(cancel)
	return preloader, done
}

func TestPreloaderListsEveryProviderAtStart(t *testing.T) {
	providers := &fakeProviders{providers: []models.Provider{newProvider(t, "a"), newProvider(t, "b")}}
	listings := &fakeListings{}

	startPreloader(t, providers, listings)

	require.Eventually(t, func() bool { return listings.count("a") == 1 && listings.count("b") == 1 }, 5*time.Second, 5*time.Millisecond,
		"a restarted server has the lists before the first form asks")
}

func TestPreloaderRefreshesAChangedProviderOnRequest(t *testing.T) {
	providers := &fakeProviders{providers: []models.Provider{newProvider(t, "a")}}
	listings := &fakeListings{}
	preloader, _ := startPreloader(t, providers, listings)
	require.Eventually(t, func() bool { return listings.count("a") == 1 }, 5*time.Second, 5*time.Millisecond)

	preloader.Request("a")

	require.Eventually(t, func() bool { return listings.count("a") == 2 }, 5*time.Second, 5*time.Millisecond,
		"a created or edited provider is listed again in the background")
}

func TestPreloaderSkipsAProviderDeletedBeforeItsTurn(t *testing.T) {
	providers := &fakeProviders{providers: []models.Provider{newProvider(t, "a")}}
	listings := &fakeListings{}
	preloader, _ := startPreloader(t, providers, listings)
	require.Eventually(t, func() bool { return listings.count("a") == 1 }, 5*time.Second, 5*time.Millisecond)

	preloader.Request("gone")

	require.Eventually(t, func() bool { return providers.askedFor("gone") }, 5*time.Second, 5*time.Millisecond)
	assert.Zero(t, listings.count("gone"), "a deleted provider has no listing to refresh")
}

func TestPreloaderEndsWithItsContextEvenWhileAListingWaits(t *testing.T) {
	providers := &fakeProviders{providers: []models.Provider{newProvider(t, "blocked")}}
	listings := &fakeListings{}
	preloader := background.NewModelPreloader(providers, listings, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- preloader.Run(ctx) }()
	require.Eventually(t, func() bool { return listings.count("blocked") == 1 }, 5*time.Second, 5*time.Millisecond)

	cancel()

	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the preloader waited for a listing past its context")
	}
}

// The lists are renewed in the background while the preloader runs, so a list is never left to age out before the form asks.
func TestPreloaderRefreshesEveryProviderAgainWhileItRuns(t *testing.T) {
	providers := &fakeProviders{providers: []models.Provider{newProvider(t, "p1")}}
	listings := &fakeListings{}
	preloader := background.NewModelPreloader(providers, listings, nil).WithRefreshEvery(5 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- preloader.Run(ctx) }()
	t.Cleanup(cancel)

	require.Eventually(t, func() bool { return listings.count("p1") >= 3 }, 5*time.Second, 5*time.Millisecond)
	cancel()
	require.NoError(t, <-done)
}

// The period of the renewal is shorter than the life of a listing, so the form finds a fresh list instead of an expired one.
func TestDefaultRefreshComesBeforeTheListingExpires(t *testing.T) {
	assert.Less(t, background.DefaultRefreshEvery, api.ListCacheTTL)
}
