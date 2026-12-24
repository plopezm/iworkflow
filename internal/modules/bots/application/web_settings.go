package application

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Web search providers the screen offers. An empty provider means web search is off (the delete use case).
const (
	searchProviderSearXNG = "searxng"
	searchProviderBrave   = "brave"
	searchProviderTavily  = "tavily"
	searchProviderExa     = "exa"
)

// maxHostLength is the longest host name a DNS name may have.
const maxHostLength = 253

// WebSearchView is the web search screen. It never carries the key: HasKey says whether one is stored.
type WebSearchView struct {
	Configured bool
	Provider   string
	BaseURL    string
	HasKey     bool
}

// WebSearchInput is what the screen sends. APIKey is typed on purpose: empty keeps the stored key, ClearKey removes it.
type WebSearchInput struct {
	Provider string
	BaseURL  string
	APIKey   string
	ClearKey bool
}

// GetWebSearch reads the saved web search configuration without its key.
type GetWebSearch struct{ store outbound.WebSettingsStore }

// NewGetWebSearch builds the use case.
func NewGetWebSearch(store outbound.WebSettingsStore) *GetWebSearch {
	return &GetWebSearch{store: store}
}

// Execute returns the configuration.
func (u *GetWebSearch) Execute(ctx context.Context) (WebSearchView, error) {
	settings, found, err := u.store.GetSearchSettings(ctx)
	if err != nil {
		return WebSearchView{}, fmt.Errorf("read web search settings: %w", err)
	}
	return WebSearchView{
		Configured: found,
		Provider:   settings.Provider,
		BaseURL:    settings.BaseURL,
		HasKey:     found && settings.APIKey != "",
	}, nil
}

// SaveWebSearch stores the web search configuration.
type SaveWebSearch struct{ store outbound.WebSettingsStore }

// NewSaveWebSearch builds the use case.
func NewSaveWebSearch(store outbound.WebSettingsStore) *SaveWebSearch {
	return &SaveWebSearch{store: store}
}

// Execute stores the configuration. SearXNG needs the address of its instance and stores no key. A hosted provider needs a
// key: the one typed, or the one stored when the provider and the endpoint stay the same. A stored key is never sent to
// another provider or endpoint: such a change needs a key typed again, and is refused otherwise.
func (u *SaveWebSearch) Execute(ctx context.Context, in WebSearchInput) error {
	provider := strings.TrimSpace(in.Provider)
	base := strings.TrimSpace(in.BaseURL)
	typed := strings.TrimSpace(in.APIKey)
	switch provider {
	case searchProviderSearXNG:
		if base == "" {
			return fmt.Errorf("%w: SearXNG needs the address of its instance", berrors.ErrInvalidWebSearch)
		}
		if err := checkServiceURL(base); err != nil {
			return err
		}
		return u.save(ctx, outbound.SearchSettings{Provider: provider, BaseURL: base})
	case searchProviderBrave, searchProviderTavily, searchProviderExa:
		if base != "" {
			if err := checkServiceURL(base); err != nil {
				return err
			}
		}
		key := typed
		if key == "" && !in.ClearKey {
			kept, err := u.storedKeyFor(ctx, provider, base)
			if err != nil {
				return err
			}
			key = kept
		}
		if key == "" {
			return fmt.Errorf("%w: %s needs an API key", berrors.ErrInvalidWebSearch, provider)
		}
		return u.save(ctx, outbound.SearchSettings{Provider: provider, BaseURL: base, APIKey: key})
	default:
		return fmt.Errorf("%w: unknown provider %q", berrors.ErrInvalidWebSearch, provider)
	}
}

// storedKeyFor returns the stored key when it may be sent to provider at base, or "" when none is stored. A stored key for
// another provider or endpoint is refused: the screen must receive a key typed again.
func (u *SaveWebSearch) storedKeyFor(ctx context.Context, provider string, base string) (string, error) {
	stored, found, err := u.store.GetSearchSettings(ctx)
	if err != nil {
		return "", fmt.Errorf("read web search settings: %w", err)
	}
	if !found || stored.APIKey == "" {
		return "", nil
	}
	if stored.Provider != provider || !sameSearchEndpoint(stored.BaseURL, base) {
		return "", fmt.Errorf("%w: the provider or the address changed, so the stored key would be sent to another endpoint; type the key again, or check \"remove the stored key\"", berrors.ErrInvalidWebSearch)
	}
	return stored.APIKey, nil
}

func (u *SaveWebSearch) save(ctx context.Context, settings outbound.SearchSettings) error {
	if err := u.store.SaveSearchSettings(ctx, settings); err != nil {
		return fmt.Errorf("save web search settings: %w", err)
	}
	return nil
}

// sameSearchEndpoint reports whether two search addresses reach the same endpoint. Two empty addresses are the same
// public API; an empty address and a set one are not, which keeps a key from moving to a host it was never typed for.
func sameSearchEndpoint(a string, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	return models.SameEndpoint(a, b)
}

// checkServiceURL accepts an http or https address with a host, no credentials and no port 0.
func checkServiceURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return fmt.Errorf("%w: the address must be an http or https URL with a host", berrors.ErrInvalidWebSearch)
	}
	if parsed.User != nil {
		return fmt.Errorf("%w: the address must not carry credentials", berrors.ErrInvalidWebSearch)
	}
	if parsed.Port() == "0" {
		return fmt.Errorf("%w: the address must not use port 0", berrors.ErrInvalidWebSearch)
	}
	return nil
}

// DeleteWebSearch turns web search off.
type DeleteWebSearch struct{ store outbound.WebSettingsStore }

// NewDeleteWebSearch builds the use case.
func NewDeleteWebSearch(store outbound.WebSettingsStore) *DeleteWebSearch {
	return &DeleteWebSearch{store: store}
}

// Execute removes the configuration.
func (u *DeleteWebSearch) Execute(ctx context.Context) error {
	if err := u.store.DeleteSearchSettings(ctx); err != nil {
		return fmt.Errorf("delete web search settings: %w", err)
	}
	return nil
}

// ListFetchExceptions returns the exceptions of one bot.
type ListFetchExceptions struct{ store outbound.WebSettingsStore }

// NewListFetchExceptions builds the use case.
func NewListFetchExceptions(store outbound.WebSettingsStore) *ListFetchExceptions {
	return &ListFetchExceptions{store: store}
}

// Execute returns the exceptions, ordered by host and port.
func (u *ListFetchExceptions) Execute(ctx context.Context, botID string) ([]outbound.FetchException, error) {
	exceptions, err := u.store.ListFetchExceptions(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("list fetch exceptions: %w", err)
	}
	return exceptions, nil
}

// AddFetchException grants a bot one exception, after the host is normalised and vetted.
type AddFetchException struct {
	store  outbound.WebSettingsStore
	bots   outbound.BotRepository
	vetter outbound.ExceptionVetter
}

// NewAddFetchException builds the use case.
func NewAddFetchException(store outbound.WebSettingsStore, bots outbound.BotRepository, vetter outbound.ExceptionVetter) *AddFetchException {
	return &AddFetchException{store: store, bots: bots, vetter: vetter}
}

// Execute adds the exception. A malformed host or port, or a host the vetter refuses, is ErrInvalidFetchException and
// nothing is stored. A bot that does not exist is ErrBotNotFound.
func (u *AddFetchException) Execute(ctx context.Context, botID string, host string, port int) error {
	if _, err := u.bots.GetBot(ctx, botID); err != nil {
		return fmt.Errorf("add fetch exception: %w", err)
	}
	canonical, err := normalizeExceptionHost(host)
	if err != nil {
		return err
	}
	if port < 0 || port > 65535 {
		return fmt.Errorf("%w: port %d is outside 0-65535", berrors.ErrInvalidFetchException, port)
	}
	if err := u.vetter.VetException(ctx, canonical); err != nil {
		return fmt.Errorf("%w: %w", berrors.ErrInvalidFetchException, err)
	}
	if err := u.store.AddFetchException(ctx, botID, outbound.FetchException{Host: canonical, Port: port}); err != nil {
		return fmt.Errorf("add fetch exception: %w", err)
	}
	return nil
}

// DeleteFetchException removes one exception of a bot.
type DeleteFetchException struct {
	store outbound.WebSettingsStore
	bots  outbound.BotRepository
}

// NewDeleteFetchException builds the use case.
func NewDeleteFetchException(store outbound.WebSettingsStore, bots outbound.BotRepository) *DeleteFetchException {
	return &DeleteFetchException{store: store, bots: bots}
}

// Execute removes the exception. A bot that does not exist is ErrBotNotFound.
func (u *DeleteFetchException) Execute(ctx context.Context, botID string, host string, port int) error {
	if _, err := u.bots.GetBot(ctx, botID); err != nil {
		return fmt.Errorf("delete fetch exception: %w", err)
	}
	canonical, err := normalizeExceptionHost(host)
	if err != nil {
		return err
	}
	if err := u.store.DeleteFetchException(ctx, botID, outbound.FetchException{Host: canonical, Port: port}); err != nil {
		return fmt.Errorf("delete fetch exception: %w", err)
	}
	return nil
}

// normalizeExceptionHost returns the canonical form of a host an exception names: a literal address, or a DNS name in
// lower case without the trailing dot. Anything else (a URL, a path, a port, a credential, a space) is refused.
func normalizeExceptionHost(raw string) (string, error) {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if host == "" || len(host) > maxHostLength {
		return "", fmt.Errorf("%w: the host is empty or too long", berrors.ErrInvalidFetchException)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.String(), nil
	}
	for _, r := range host {
		allowed := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_'
		if !allowed {
			return "", fmt.Errorf("%w: %q is not a host name", berrors.ErrInvalidFetchException, raw)
		}
	}
	return host, nil
}
