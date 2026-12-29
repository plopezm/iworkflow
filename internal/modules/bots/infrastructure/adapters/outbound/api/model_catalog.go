package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	corecatalog "iworkflow/internal/core/modelcatalog"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

const (
	// MaxListBytes caps the answer of a models listing. A provider with a larger catalog is refused, not read whole.
	MaxListBytes = 1 << 20
	// listTimeout bounds one listing over HTTP, retries included.
	listTimeout = 15 * time.Second
	// listCacheTTL is how long a successful listing is reused: the form is rendered often and a listing is a network round trip
	// (or, for codex, a process start).
	listCacheTTL = 5 * time.Minute
	// anthropicListLimit asks for the whole Anthropic catalog in one page.
	anthropicListLimit = 1000
)

// listingEntry is a successful listing and when it was fetched.
type listingEntry struct {
	fetchedAt time.Time
	ids       []string
}

// ModelCatalog lists the models of a provider for the bot form. OpenAI-compatible and Anthropic providers answer their models
// endpoint with the provider's own credential, through the same transport as the chat calls; claude-code offers the aliases the
// CLI takes; codex lists its CLI catalog through the shared core catalog. A successful listing is cached for a while, per
// provider, so a render does not repeat a network or process call.
type ModelCatalog struct {
	transport *Transport
	codexBin  string

	mu     sync.Mutex
	cache  map[string]listingEntry
	flight singleflight.Group
}

var _ outbound.ModelCatalog = (*ModelCatalog)(nil)

// NewModelCatalog builds the catalog. A nil transport gets the default one; an empty bin means the codex CLI on the PATH.
func NewModelCatalog(transport *Transport, bin string) *ModelCatalog {
	if transport == nil {
		transport = NewTransport(nil, nil)
	}
	if bin == "" {
		bin = codexBinary
	}
	return &ModelCatalog{transport: transport, codexBin: bin, cache: make(map[string]listingEntry)}
}

// Models lists the models of provider. A retired Anthropic token is refused, as the chat calls refuse it: it is never sent.
func (c *ModelCatalog) Models(ctx context.Context, provider models.Provider) ([]string, error) {
	if provider.Retired() {
		return nil, retiredProviderError(provider)
	}
	if provider.Kind() == models.KindClaudeCode {
		return corecatalog.ClaudeAliases(), nil
	}
	key := listingKey(provider)
	if ids, ok := c.cached(key); ok {
		return ids, nil
	}
	value, err, _ := c.flight.Do(key, func() (any, error) {
		ids, err := c.fetch(ctx, provider)
		if err != nil {
			return nil, err
		}
		c.store(key, ids)
		return ids, nil
	})
	if err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	return cloneIDs(value.([]string)), nil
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

// cached returns the listing of key while it is fresh.
func (c *ModelCatalog) cached(key string) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, found := c.cache[key]
	if !found || time.Since(entry.fetchedAt) >= listCacheTTL {
		return nil, false
	}
	return cloneIDs(entry.ids), true
}

// store keeps a successful listing. Failures are not kept, so the next render asks again.
func (c *ModelCatalog) store(key string, ids []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cache[key] = listingEntry{fetchedAt: time.Now(), ids: cloneIDs(ids)}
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
