package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	corecatalog "iworkflow/internal/core/modelcatalog"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

const (
	// MaxListBytes caps the answer of a models listing. A provider with a larger catalog is refused, not read whole.
	MaxListBytes = 1 << 20
	// listTimeout bounds one listing over HTTP, retries included.
	listTimeout = 15 * time.Second
	// ListCacheTTL is how long a successful listing is reused: the form is rendered often and a listing is a network round trip
	// (or, for codex, a process start). The preloader renews the lists before it (see background.DefaultRefreshEvery).
	ListCacheTTL = 5 * time.Minute
	// anthropicListLimit asks for the whole Anthropic catalog in one page.
	anthropicListLimit = 1000
)

// errCatalogClosed is the listing error once Close has run: the catalog starts no listing after its shutdown.
var errCatalogClosed = errors.New("el catálogo de modelos está cerrado")

// listingEntry is a successful listing, the provider it belongs to, and when it was fetched.
type listingEntry struct {
	providerID string
	fetchedAt  time.Time
	ids        []string
}

// flight is a listing in progress. Every caller that asks for the same listing waits on done; the answer is set before done closes.
type flight struct {
	providerID string
	// generation is the provider's generation when the listing started; see Invalidate.
	generation uint64
	done       chan struct{}
	ids        []string
	err        error
}

// ModelCatalog lists the models of a provider for the bot form. OpenAI-compatible and Anthropic providers answer their models
// endpoint with the provider's own credential, through the same transport as the chat calls; claude-code offers the aliases the
// CLI takes; codex lists its CLI catalog through the shared core catalog.
//
// A successful listing is cached for a while, per provider configuration. A listing runs on the catalog's own lifetime, not on
// the caller's: a caller that gives up leaves the others with their answer. A failed listing is never cached. Invalidate drops
// the listings of a provider that changed or was deleted, and a listing that was in progress for the old configuration does not
// store its answer. Close cancels the listings in progress and waits for them.
type ModelCatalog struct {
	transport *Transport
	codexBin  string

	// ctx bounds every listing the catalog starts; Close cancels it.
	ctx    context.Context
	cancel context.CancelFunc
	// wg counts the listings in progress; Close waits for them.
	wg sync.WaitGroup

	mu sync.Mutex
	// closed is set by Close: no listing starts after it.
	closed bool
	cache  map[string]listingEntry
	// flights are the listings in progress, by listing key.
	flights map[string]*flight
	// generations counts the Invalidate calls of each provider id: a listing that started before the last one is not stored.
	generations map[string]uint64
}

var _ outbound.ModelCatalog = (*ModelCatalog)(nil)

// NewModelCatalog builds the catalog. A nil transport gets the default one; an empty bin means the codex CLI on the PATH. Close
// releases it.
func NewModelCatalog(transport *Transport, bin string) *ModelCatalog {
	if transport == nil {
		transport = NewTransport(nil, nil)
	}
	if bin == "" {
		bin = codexBinary
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &ModelCatalog{
		transport:   transport,
		codexBin:    bin,
		ctx:         ctx,
		cancel:      cancel,
		cache:       make(map[string]listingEntry),
		flights:     make(map[string]*flight),
		generations: make(map[string]uint64),
	}
}

// Models lists the models of provider. A retired Anthropic token is refused, as the chat calls refuse it: it is never sent. A
// listing at hand is returned without asking the provider; otherwise the listing is asked, and the caller waits for it or for ctx.
func (c *ModelCatalog) Models(ctx context.Context, provider models.Provider) ([]string, error) {
	if provider.Retired() {
		return nil, retiredProviderError(provider)
	}
	if ids, ok := c.Cached(provider); ok {
		return ids, nil
	}
	return c.await(ctx, provider)
}

// Refresh asks the provider for its models even when a listing is at hand, stores the answer, and returns it. A listing already
// in progress for the same configuration is waited for instead of asked again. The claude-code aliases are asked of no one.
func (c *ModelCatalog) Refresh(ctx context.Context, provider models.Provider) ([]string, error) {
	if provider.Retired() {
		return nil, retiredProviderError(provider)
	}
	if provider.Kind() == models.KindClaudeCode {
		// The aliases are the listing of this kind: there is no endpoint to ask.
		return corecatalog.ClaudeAliases(), nil
	}
	return c.await(ctx, provider)
}

// Cached returns the listing at hand of provider without asking anything: a fresh successful listing of the same configuration.
// The aliases of claude-code are always at hand. A retired provider has none.
func (c *ModelCatalog) Cached(provider models.Provider) ([]string, bool) {
	if provider.Retired() {
		return nil, false
	}
	if provider.Kind() == models.KindClaudeCode {
		return corecatalog.ClaudeAliases(), true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, found := c.cache[listingKey(provider)]
	if !found || time.Since(entry.fetchedAt) >= ListCacheTTL {
		return nil, false
	}
	return cloneIDs(entry.ids), true
}

// Invalidate drops the listings of the provider with this id, because it changed or was deleted. A listing still in progress
// for the id is not stored when it ends, since it was asked of the configuration that is gone.
func (c *ModelCatalog) Invalidate(providerID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generations[providerID]++
	for key, entry := range c.cache {
		if entry.providerID == providerID {
			delete(c.cache, key)
		}
	}
	for key, f := range c.flights {
		if f.providerID == providerID {
			delete(c.flights, key)
		}
	}
}

// Close cancels the listings in progress, waits until they have ended, and starts no new one.
func (c *ModelCatalog) Close() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	c.cancel()
	c.wg.Wait()
}

// await waits for the listing of provider, or for ctx. The listing itself does not stop when ctx does.
func (c *ModelCatalog) await(ctx context.Context, provider models.Provider) ([]string, error) {
	f, err := c.start(provider)
	if err != nil {
		return nil, err
	}
	select {
	case <-f.done:
		if f.err != nil {
			return nil, fmt.Errorf("list models: %w", f.err)
		}
		return cloneIDs(f.ids), nil
	case <-ctx.Done():
		return nil, fmt.Errorf("list models: %w", ctx.Err())
	}
}

// start returns the listing in progress for provider, or starts one.
func (c *ModelCatalog) start(provider models.Provider) (*flight, error) {
	key := listingKey(provider)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errCatalogClosed
	}
	if f, ok := c.flights[key]; ok {
		return f, nil
	}
	f := &flight{providerID: provider.ID(), generation: c.generations[provider.ID()], done: make(chan struct{})}
	c.flights[key] = f
	c.wg.Add(1)
	go c.run(key, f, provider)
	return f, nil
}

// run asks the provider and publishes the answer. Only a successful answer of the configuration the provider still has is stored.
func (c *ModelCatalog) run(key string, f *flight, provider models.Provider) {
	defer c.wg.Done()
	ids, err := c.fetch(c.ctx, provider)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.flights[key] == f {
		delete(c.flights, key)
	}
	if err == nil && c.generations[f.providerID] == f.generation {
		c.cache[key] = listingEntry{providerID: f.providerID, fetchedAt: time.Now(), ids: cloneIDs(ids)}
	}
	f.ids, f.err = ids, err
	close(f.done)
}

// fetch lists the provider's models without the cache.
func (c *ModelCatalog) fetch(ctx context.Context, provider models.Provider) ([]string, error) {
	if provider.Kind() == models.KindCodex {
		ids, err := corecatalog.CodexModels(ctx, c.codexBin, codexEnv(os.Environ()), corecatalog.CodexCatalogTimeout)
		if err != nil {
			return nil, fmt.Errorf("list codex models: %w", err)
		}
		return ids, nil
	}
	return c.fetchHTTP(ctx, provider)
}

// fetchHTTP reads the models endpoint of an OpenAI-compatible or Anthropic provider.
func (c *ModelCatalog) fetchHTTP(ctx context.Context, provider models.Provider) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	endpoint := provider.BaseURL() + "/models"
	headers := map[string]string{}
	if provider.Kind() == models.KindAnthropic {
		endpoint = fmt.Sprintf("%s/v1/models?limit=%d", provider.BaseURL(), anthropicListLimit)
		headers["anthropic-version"] = anthropicVersion
	}
	raw, err := c.transport.getJSON(ctx, provider, endpoint, headers, MaxListBytes)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.transport.decode(provider, endpoint, raw, &answer); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(answer.Data))
	seen := make(map[string]bool, len(answer.Data))
	for _, item := range answer.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}

// listingKey identifies a listing by everything that changes the answer: the provider, its kind, its endpoint and its credential
// (hashed, so the cache never holds the secret itself).
func listingKey(provider models.Provider) string {
	sum := sha256.Sum256([]byte(provider.ID() + "\x00" + string(provider.Kind()) + "\x00" + provider.BaseURL() + "\x00" + provider.Secret()))
	return hex.EncodeToString(sum[:])
}

func cloneIDs(ids []string) []string {
	out := make([]string, len(ids))
	copy(out, ids)
	return out
}
