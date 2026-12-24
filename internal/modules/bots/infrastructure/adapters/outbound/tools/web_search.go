package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Names of the search providers a SearchConfig can select.
const (
	SearchSearXNG string = "searxng"
	SearchBrave   string = "brave"
	SearchTavily  string = "tavily"
	SearchExa     string = "exa"
)

// Limits of the search adapters.
const (
	// webSearchMaxBody caps the reply of a search provider.
	webSearchMaxBody int64 = 1 << 20
	// webSearchErrorBody is how much of an error reply appears in the error text.
	webSearchErrorBody int = 200
	// webSearchMaxTitle and webSearchMaxSnippet cap each result shown to the model.
	webSearchMaxTitle   int = 200
	webSearchMaxSnippet int = 500
	// webSearchRedacted replaces the API key wherever it would appear.
	webSearchRedacted string = "[redacted]"
)

// SearchConfig selects the search provider and gives it its credentials. The zero value means no web search: the tool is
// not offered. The adapters read nothing from the environment; the caller passes this value in.
type SearchConfig struct {
	// Provider is one of the Search constants; empty means no web search.
	Provider string
	// BaseURL is the address of the service. SearXNG requires it (the address of the instance). The hosted providers
	// use their public API when it is empty.
	BaseURL string
	// APIKey is the credential of Brave, Tavily and Exa. It never appears in tool output, errors or logs.
	APIKey string
}

// searchClient is one search provider over the network guard. The guard allows exactly the host and port of the
// configured address, so a self-hosted instance on the loopback address is reachable only at that address.
type searchClient struct {
	provider string
	endpoint *url.URL
	apiKey   string
	client   *http.Client
}

// searchHit is one result as the providers name their fields. Each provider fills some of the fields.
type searchHit struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Content     string `json:"content"`
	Description string `json:"description"`
	Text        string `json:"text"`
}

// NewSearchProvider returns the provider the config selects, or nil when the config selects none. It validates the
// config: an unknown provider, a missing key or address, or an address that is not absolute http or https is an error.
// The options reach the network guard; tests use them to replace the resolver and the dialer.
func NewSearchProvider(cfg SearchConfig, opts ...netguard.Option) (outbound.SearchProvider, error) {
	if cfg.Provider == "" {
		return nil, nil
	}
	base := strings.TrimSpace(cfg.BaseURL)
	switch cfg.Provider {
	case SearchSearXNG:
		if base == "" {
			return nil, errors.New("searxng needs the base URL of the instance")
		}
	case SearchBrave, SearchTavily, SearchExa:
		if strings.TrimSpace(cfg.APIKey) == "" {
			return nil, fmt.Errorf("search provider %s needs an API key", cfg.Provider)
		}
		if base == "" {
			base = defaultSearchBase(cfg.Provider)
		}
	default:
		return nil, fmt.Errorf("unknown search provider %q", cfg.Provider)
	}
	endpoint, err := searchEndpoint(cfg.Provider, base)
	if err != nil {
		return nil, err
	}
	if endpoint.Port() == "0" {
		// Port 0 in an exception means every port of the host; the search endpoint is one exact address.
		return nil, errors.New("the search base URL must not use port 0")
	}
	allow := netguard.Allow{Host: endpoint.Hostname(), Port: portOf(endpoint)}
	client := netguard.NewClient(netguard.Policy{Pinned: []netguard.Allow{allow}}, opts...)
	// A search endpoint does not redirect. Following one would forward the API key header or body to the new host.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &searchClient{
		provider: cfg.Provider,
		endpoint: endpoint,
		apiKey:   strings.TrimSpace(cfg.APIKey),
		client:   client,
	}, nil
}

// defaultSearchBase returns the public API address of a hosted provider.
func defaultSearchBase(provider string) string {
	switch provider {
	case SearchBrave:
		return "https://api.search.brave.com"
	case SearchTavily:
		return "https://api.tavily.com"
	case SearchExa:
		return "https://api.exa.ai"
	}
	return ""
}

// searchEndpoint returns the URL the provider searches with, built on base. The base must be an absolute http or https
// address without credentials.
func searchEndpoint(provider string, base string) (*url.URL, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, errors.New("the search base URL must be an absolute http or https address without credentials")
	}
	switch provider {
	case SearchBrave:
		return u.JoinPath("res", "v1", "web", "search"), nil
	case SearchSearXNG, SearchTavily, SearchExa:
		return u.JoinPath("search"), nil
	}
	return nil, fmt.Errorf("unknown search provider %q", provider)
}

// portOf returns the port of a URL, or the default port of its scheme.
func portOf(u *url.URL) int {
	if port, err := strconv.Atoi(u.Port()); err == nil && u.Port() != "" {
		return port
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}

// Search runs the query with the provider and returns at most limit results that have a web address.
func (s *searchClient) Search(ctx context.Context, query string, limit int) ([]outbound.SearchResult, error) {
	req, err := s.newRequest(ctx, query, limit)
	if err != nil {
		return nil, s.fail(err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		// The transport error carries the URL and the resolved address; the model is told only what it can act on.
		return nil, s.fail(fmt.Errorf("%s search failed: %w", s.provider, fetchFailure(err, false)))
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, webSearchMaxBody+1))
	if err != nil {
		return nil, s.fail(fmt.Errorf("read %s reply: %w", s.provider, err))
	}
	if int64(len(raw)) > webSearchMaxBody {
		return nil, s.fail(fmt.Errorf("%s reply is larger than 1 MiB", s.provider))
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		snippet := clipRunes(strings.ToValidUTF8(string(raw), "?"), webSearchErrorBody)
		message := fmt.Sprintf("%s returned HTTP %d %s", s.provider, resp.StatusCode, http.StatusText(resp.StatusCode))
		if snippet != "" {
			// The body of an error page is as untrusted as any page.
			message += "\n" + wrapUntrusted(s.provider, snippet)
		}
		return nil, s.fail(errors.New(message))
	}
	hits, err := s.parse(raw)
	if err != nil {
		return nil, s.fail(fmt.Errorf("read %s results: %w", s.provider, err))
	}
	return toSearchResults(hits, limit), nil
}

// newRequest builds the request of the provider: a GET with the query in the URL for SearXNG and Brave, and a POST with
// a JSON body for Tavily and Exa. Each provider gets its credential where it expects it.
func (s *searchClient) newRequest(ctx context.Context, query string, limit int) (*http.Request, error) {
	switch s.provider {
	case SearchSearXNG, SearchBrave:
		u := *s.endpoint
		values := u.Query()
		values.Set("q", query)
		if s.provider == SearchSearXNG {
			values.Set("format", "json")
		} else {
			values.Set("count", strconv.Itoa(limit))
		}
		u.RawQuery = values.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, fmt.Errorf("build %s request: %w", s.provider, err)
		}
		req.Header.Set("Accept", "application/json")
		if s.provider == SearchBrave {
			req.Header.Set("X-Subscription-Token", s.apiKey)
		}
		return req, nil
	case SearchTavily, SearchExa:
		payload := map[string]any{"query": query, "max_results": limit}
		if s.provider == SearchTavily {
			payload["api_key"] = s.apiKey
		} else {
			payload = map[string]any{
				"query":      query,
				"numResults": limit,
				"contents":   map[string]any{"text": map[string]any{"maxCharacters": webSearchMaxSnippet}},
			}
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode %s request: %w", s.provider, err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint.String(), bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("build %s request: %w", s.provider, err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		if s.provider == SearchExa {
			req.Header.Set("x-api-key", s.apiKey)
		}
		return req, nil
	}
	return nil, fmt.Errorf("unknown search provider %q", s.provider)
}

// parse reads the results of the reply. Brave nests them under "web"; the others use a top-level "results" list.
// Unknown fields are ignored.
func (s *searchClient) parse(raw []byte) ([]searchHit, error) {
	if s.provider == SearchBrave {
		var reply struct {
			Web struct {
				Results []searchHit `json:"results"`
			} `json:"web"`
		}
		if err := json.Unmarshal(raw, &reply); err != nil {
			return nil, fmt.Errorf("decode reply: %w", err)
		}
		return reply.Web.Results, nil
	}
	var reply struct {
		Results []searchHit `json:"results"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return nil, fmt.Errorf("decode reply: %w", err)
	}
	return reply.Results, nil
}

// fail returns err with the API key removed from its text. The chain is cut on purpose: a wrapped error may still
// carry the key.
func (s *searchClient) fail(err error) error {
	msg := err.Error()
	if s.apiKey != "" {
		msg = strings.ReplaceAll(msg, s.apiKey, webSearchRedacted)
	}
	return errors.New(msg)
}

// toSearchResults keeps the first limit hits with an http or https address, with their markup removed and their length
// capped.
func toSearchResults(hits []searchHit, limit int) []outbound.SearchResult {
	out := make([]outbound.SearchResult, 0, limit)
	for _, hit := range hits {
		if len(out) == limit {
			break
		}
		link := strings.TrimSpace(hit.URL)
		if !isWebAddress(link) {
			continue
		}
		snippet := firstNonEmpty(hit.Content, hit.Description, hit.Text)
		out = append(out, outbound.SearchResult{
			Title:   clipRunes(htmlToText(hit.Title, ""), webSearchMaxTitle),
			URL:     link,
			Snippet: clipRunes(htmlToText(snippet, ""), webSearchMaxSnippet),
		})
	}
	return out
}

// isWebAddress reports whether raw is an absolute http or https address with a host.
func isWebAddress(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// firstNonEmpty returns the first value that is not empty.
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// clipRunes returns at most limit characters of s, without splitting a character.
func clipRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}
