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
	// local is the instance the app manages, used while no provider is saved; nil when there is none.
	local outbound.LocalSearchState
}

// ErrLocalSearchUnavailable reports a web search while the managed instance cannot answer.
var ErrLocalSearchUnavailable = errors.New("the local web search is not available")

var _ outbound.SearchProvider = (*StoredSearch)(nil)

// NewStoredSearch builds the provider over the settings store. The options reach the network guard, as in NewSearchProvider.
func NewStoredSearch(settings outbound.WebSettingsStore, opts ...netguard.Option) *StoredSearch {
	return &StoredSearch{settings: settings, opts: opts}
}

// WithLocal sets the managed instance that answers while no provider is saved.
func (s *StoredSearch) WithLocal(local outbound.LocalSearchState) *StoredSearch {
	s.local = local
	return s
}

// localSettings are the settings of the managed instance, or why it cannot be used.
func (s *StoredSearch) localSettings() (outbound.SearchSettings, error) {
	if s.local == nil {
		return outbound.SearchSettings{}, ErrSearchNotConfigured
	}
	switch status := s.local.Status(); status.Phase {
	case outbound.LocalSearchRunning:
		return outbound.SearchSettings{Provider: "searxng", BaseURL: status.URL}, nil
	case outbound.LocalSearchDisabled:
		return outbound.SearchSettings{}, ErrSearchNotConfigured
	case outbound.LocalSearchFailed:
		return outbound.SearchSettings{}, fmt.Errorf("%w: the local search failed (%s)", ErrLocalSearchUnavailable, status.Detail)
	case outbound.LocalSearchNotEnabled:
		return outbound.SearchSettings{}, fmt.Errorf("%w: the local search is not enabled: turn it on in the bots' web search, or save a provider there", ErrLocalSearchUnavailable)
	case outbound.LocalSearchOff:
		// Off means the demand of this very run has not been noticed yet: the supervisor reads it every few seconds, so the
		// instance is not running yet, and it starts shortly after a bot needs it.
		return outbound.SearchSettings{}, fmt.Errorf("%w: the local search is not running yet: it starts a few seconds after a bot needs it", ErrLocalSearchUnavailable)
	default:
		// Installing or starting: the instance is on its way.
		return outbound.SearchSettings{}, fmt.Errorf("%w: it is still being installed or started, try again in a few minutes", ErrLocalSearchUnavailable)
	}
}

// Search implements outbound.SearchProvider. Without a saved provider it uses the managed instance; without one it fails
// with ErrSearchNotConfigured.
func (s *StoredSearch) Search(ctx context.Context, query string, limit int) ([]outbound.SearchResult, error) {
	stored, found, err := s.settings.GetSearchSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the web search settings: %w", err)
	}
	if !found {
		if stored, err = s.localSettings(); err != nil {
			return nil, err
		}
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
