// Package background holds the long-running loops of the bots module. The composition root runs each one in a goroutine it owns
// and waits for it on shutdown.
package background

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

// ProviderSource reads the providers whose model lists are preloaded.
type ProviderSource interface {
	ListProviders(ctx context.Context) ([]models.Provider, error)
	GetProvider(ctx context.Context, id string) (models.Provider, error)
}

// ListingRefresher asks a provider for its models and keeps the answer for the form.
type ListingRefresher interface {
	Refresh(ctx context.Context, provider models.Provider) ([]string, error)
}

// ModelPreloader keeps the model lists of the providers at hand for the bot form, the way the agent settings keep their catalog: it
// lists every provider once the loop starts, and again each provider a create, an edit or a delete names. A refresh that fails
// keeps nothing, so the form asks for the list itself and shows the failure.
type ModelPreloader struct {
	providers ProviderSource
	listings  ListingRefresher
	logger    *slog.Logger

	mu sync.Mutex
	// pending are the provider ids requested since the last batch; a provider requested twice is listed once.
	pending map[string]struct{}
	// wake tells the loop that a request is pending; one signal is enough, the batch is read as a whole.
	wake chan struct{}
}

// NewModelPreloader builds the preloader. A nil logger logs to the default one.
func NewModelPreloader(providers ProviderSource, listings ListingRefresher, logger *slog.Logger) *ModelPreloader {
	if logger == nil {
		logger = slog.Default()
	}
	return &ModelPreloader{
		providers: providers,
		listings:  listings,
		logger:    logger,
		pending:   make(map[string]struct{}),
		wake:      make(chan struct{}, 1),
	}
}

// Request asks for the list of the provider with this id to be listed again. It never blocks: a request made while a listing runs
// waits for the next batch, and a provider deleted before its turn is skipped.
func (p *ModelPreloader) Request(providerID string) {
	p.mu.Lock()
	p.pending[providerID] = struct{}{}
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// Run lists every provider at once, so a restarted server has the lists before the first form asks, and then the providers
// requested, until ctx ends. It returns nil when ctx ends; a listing in progress ends with its own bound.
func (p *ModelPreloader) Run(ctx context.Context) error {
	p.refreshAll(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-p.wake:
			p.refreshPending(ctx)
		}
	}
}

// refreshAll lists every provider.
func (p *ModelPreloader) refreshAll(ctx context.Context) {
	providers, err := p.providers.ListProviders(ctx)
	if err != nil {
		if ctx.Err() == nil {
			p.logger.Warn("the providers could not be read to preload their model lists", "error", err)
		}
		return
	}
	for _, provider := range providers {
		if ctx.Err() != nil {
			return
		}
		p.refresh(ctx, provider)
	}
}

// refreshPending lists the providers requested since the last batch that still exist.
func (p *ModelPreloader) refreshPending(ctx context.Context) {
	p.mu.Lock()
	ids := make([]string, 0, len(p.pending))
	for id := range p.pending {
		ids = append(ids, id)
	}
	clear(p.pending)
	p.mu.Unlock()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		provider, err := p.providers.GetProvider(ctx, id)
		if err != nil {
			if !errors.Is(err, berrors.ErrProviderNotFound) && ctx.Err() == nil {
				p.logger.Warn("a changed provider could not be read to preload its model list", "error", err)
			}
			continue
		}
		p.refresh(ctx, provider)
	}
}

// refresh lists one provider; a failure is logged and keeps nothing.
func (p *ModelPreloader) refresh(ctx context.Context, provider models.Provider) {
	if _, err := p.listings.Refresh(ctx, provider); err != nil && ctx.Err() == nil {
		p.logger.Warn("the model list of a provider could not be preloaded", "provider", provider.Name(), "error", err)
	}
}
