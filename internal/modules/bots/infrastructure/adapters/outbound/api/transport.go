// Package api is the only place that talks to model providers over HTTP. Errors it returns never carry the provider
// secret: the secret is scrubbed from every provider message, and net/http errors are rebuilt as plain text.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
)

const (
	// maxResponseBytes caps every provider answer, so a hostile or broken server cannot exhaust memory.
	maxResponseBytes = 8 << 20
	// maxAttempts is the number of tries of one call, the first included.
	maxAttempts = 3
	baseBackoff = 500 * time.Millisecond
	// maxRetryAfter caps the Retry-After a provider asks for.
	maxRetryAfter = 30 * time.Second
	// maxProviderText caps the text of a provider error that is kept in the error.
	maxProviderText = 512
	// defaultTimeout bounds a whole call when the caller gives no client.
	defaultTimeout = 2 * time.Minute
	redacted       = "[redacted]"
)

// Sleeper waits for d or until ctx is done. Tests inject one that does not wait.
type Sleeper func(ctx context.Context, d time.Duration) error

// Transport sends the JSON calls of the adapters: auth, timeouts, the body cap, retries and the error mapping.
type Transport struct {
	client *http.Client
	sleep  Sleeper
}

// NewTransport builds the transport. A nil client gets a default one with an explicit timeout; a nil sleeper waits for
// real.
func NewTransport(client *http.Client, sleep Sleeper) *Transport {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	if sleep == nil {
		sleep = sleepFor
	}
	return &Transport{client: client, sleep: sleep}
}

func sleepFor(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("wait for retry: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}

// postJSON posts the body and returns the answer of a 2xx reply. It retries 429, 5xx and network failures, three
// attempts at most, with exponential backoff or the provider's Retry-After (capped at 30 seconds). Other statuses fail
// at once.
func (t *Transport) postJSON(ctx context.Context, provider models.Provider, endpoint string, headers map[string]string, body any) ([]byte, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("%w: encode request: %w", berrors.ErrProviderRequest, err)
	}
	scrub := newScrubber(provider, endpoint)
	var last error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		raw, result := t.attempt(ctx, provider, scrub, endpoint, headers, payload)
		if result.err == nil {
			return raw, nil
		}
		last = result.err
		if !result.retryable || attempt == maxAttempts {
			return nil, last
		}
		wait := result.retryAfter
		if wait <= 0 {
			wait = baseBackoff << (attempt - 1)
		}
		if err := t.sleep(ctx, wait); err != nil {
			return nil, fmt.Errorf("provider call stopped: %w", err)
		}
	}
	return nil, last
}

// decode reads a 2xx answer. A decoding error is scrubbed, because a provider may echo the credential in its body.
func (t *Transport) decode(provider models.Provider, endpoint string, raw []byte, into any) error {
	if err := json.Unmarshal(raw, into); err != nil {
		return newScrubber(provider, endpoint).wrap(berrors.ErrProviderResponse, err)
	}
	return nil
}

// attemptResult says how one attempt ended and whether another may follow.
type attemptResult struct {
	err        error
	retryable  bool
	retryAfter time.Duration
}

func (t *Transport) attempt(ctx context.Context, provider models.Provider, scrub scrubber, endpoint string, headers map[string]string, payload []byte) ([]byte, attemptResult) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, attemptResult{err: scrub.wrap(berrors.ErrProviderRequest, err)}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	if name, value := provider.AuthHeader(); name != "" {
		req.Header.Set(name, value)
	}

	resp, err := t.client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, attemptResult{err: fmt.Errorf("provider call stopped: %w", ctxErr)}
		}
		return nil, attemptResult{err: scrub.wrap(berrors.ErrProviderRequest, err), retryable: true}
	}
	// A close error after the answer was read changes nothing for the caller, so it is not reported.
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, attemptResult{err: scrub.wrap(berrors.ErrProviderRequest, err), retryable: ctx.Err() == nil}
	}
	if len(raw) > maxResponseBytes {
		return nil, attemptResult{err: fmt.Errorf("%w: the answer is larger than %d bytes", berrors.ErrProviderResponse, maxResponseBytes)}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return raw, attemptResult{}
	}
	statusErr := &berrors.ProviderStatusError{
		Status:  resp.StatusCode,
		Message: truncateText(scrub.text(string(raw)), maxProviderText),
	}
	return nil, attemptResult{
		err:        statusErr,
		retryable:  resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500,
		retryAfter: retryAfter(resp.Header.Get("Retry-After")),
	}
}

// scrubber removes the credential, in every form a server might echo it, and the query of the endpoint.
type scrubber struct {
	forms        []string
	endpoint     string
	safeEndpoint string
}

func newScrubber(provider models.Provider, endpoint string) scrubber {
	return scrubber{forms: secretForms(provider.Secret()), endpoint: endpoint, safeEndpoint: safeEndpoint(endpoint)}
}

// text returns msg without the credential and with the endpoint reduced to scheme, host and path.
func (s scrubber) text(msg string) string {
	if s.endpoint != "" {
		msg = strings.ReplaceAll(msg, s.endpoint, s.safeEndpoint)
	}
	for _, form := range s.forms {
		msg = strings.ReplaceAll(msg, form, redacted)
	}
	return msg
}

// wrap keeps the sentinel and the scrubbed text of err. The chain of err is dropped on purpose: net/http errors print
// URLs and can print more.
func (s scrubber) wrap(sentinel error, err error) error {
	return fmt.Errorf("%w: %s", sentinel, s.text(err.Error()))
}

// secretForms lists the secret as it can appear in text: raw, URL-escaped, and JSON-escaped with and without HTML
// escaping. The longest forms come first, so a shorter one never splits a longer one.
func secretForms(secret string) []string {
	if secret == "" {
		return nil
	}
	forms := []string{secret, url.QueryEscape(secret), "Bearer " + secret}
	for _, escapeHTML := range []bool{true, false} {
		var buf bytes.Buffer
		encoder := json.NewEncoder(&buf)
		encoder.SetEscapeHTML(escapeHTML)
		if err := encoder.Encode(secret); err == nil {
			encoded := strings.TrimSpace(buf.String())
			forms = append(forms, strings.TrimSuffix(strings.TrimPrefix(encoded, `"`), `"`))
		}
	}
	sort.Slice(forms, func(i, j int) bool { return len(forms[i]) > len(forms[j]) })
	return forms
}

// safeEndpoint keeps the scheme, host and path of an endpoint, without userinfo or query.
func safeEndpoint(endpoint string) string {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" {
		return "[endpoint]"
	}
	return parsed.Scheme + "://" + parsed.Host + parsed.EscapedPath()
}

// retryAfter reads a Retry-After header, in seconds or as a date, capped at 30 seconds. Zero means none.
func retryAfter(header string) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0
	}
	var wait time.Duration
	if seconds, err := strconv.Atoi(header); err == nil {
		wait = time.Duration(seconds) * time.Second
	} else if when, err := http.ParseTime(header); err == nil {
		wait = time.Until(when)
	}
	if wait <= 0 {
		return 0
	}
	if wait > maxRetryAfter {
		return maxRetryAfter
	}
	return wait
}

// truncateText cuts text to at most limit bytes, on a rune boundary.
func truncateText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "..."
}
