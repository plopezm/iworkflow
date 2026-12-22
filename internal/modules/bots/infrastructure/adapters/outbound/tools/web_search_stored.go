package tools

import (
	"context"
	"errors"
	"fmt"

	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// ErrSearchNotConfigured reports a web search while the app has no search provider saved.
var ErrSearchNotConfigured = errors.New("web search is not configured: a provider must be chosen in the bots settings")

// StoredSearch is a SearchProvider that reads the saved configuration on every search. A change made in the screens
// applies to the next search, with no restart.
type StoredSearch struct {
	settings outbound.WebSettingsStore
	opts     []netguard.Option
}

var _ outbound.SearchProvider = (*StoredSearch)(nil)

// NewStoredSearch builds the provider over the settings store. The options reach the network guard, as in NewSearchProvider.
func NewStoredSearch(settings outbound.WebSettingsStore, opts ...netguard.Option) *StoredSearch {
	return &StoredSearch{settings: settings, opts: opts}
}

// Search implements outbound.SearchProvider. Without a saved provider it fails with ErrSearchNotConfigured.
func (s *StoredSearch) Search(ctx context.Context, query string, limit int) ([]outbound.SearchResult, error) {
	stored, found, err := s.settings.GetSearchSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the web search settings: %w", err)
	}
	if !found {
		return nil, ErrSearchNotConfigured
	}
	provider, err := NewSearchProvider(SearchConfig{Provider: stored.Provider, BaseURL: stored.BaseURL, APIKey: stored.APIKey}, s.opts...)
	if err != nil {
		return nil, fmt.Errorf("web search settings: %w", err)
	}
	if provider == nil {
		return nil, ErrSearchNotConfigured
	}
	results, err := provider.Search(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("web search: %w", err)
	}
	return results, nil
}
