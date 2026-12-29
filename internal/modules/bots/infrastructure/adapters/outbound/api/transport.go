// Package api is the only place that talks to model providers over HTTP. Errors it returns never carry the provider
// secret: the secret is scrubbed from every provider message, and net/http errors are rebuilt as plain text.
package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf16"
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
	// maxRedirectTarget caps the target of a redirect that is named in its error.
	maxRedirectTarget = 256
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
// real. The transport never follows a redirect, whatever policy the client carries: the host the redirect names would
// receive the credential and the request body. It works on a copy of the client, so the caller's client is not changed.
//
// The no-redirect guarantee holds for the client's redirect policy only. An injected Transport (any http.RoundTripper)
// that follows redirects by itself defeats it. The default client built by di.NewProviderClient does not: its
// *http.Transport never follows a redirect.
func NewTransport(client *http.Client, sleep Sleeper) *Transport {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	pinned := *client
	pinned.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if sleep == nil {
		sleep = sleepFor
	}
	return &Transport{client: &pinned, sleep: sleep}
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

// postJSON posts the body and returns the answer of a 2xx reply. It retries 429, 5xx and connection failures, three
// attempts at most, with exponential backoff or the provider's Retry-After (capped at 30 seconds). A timeout is retried
// only when no connection was made, that is a dial or connect timeout: the request never reached the provider. A timeout
// after the connection was made (the response header or body, or http.Client.Timeout while waiting) is not retried,
// because the provider may still be working on the call. Other statuses, redirects included, fail at once.
func (t *Transport) postJSON(ctx context.Context, provider models.Provider, endpoint string, headers map[string]string, body any) ([]byte, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("%w: encode request: %w", berrors.ErrProviderRequest, err)
	}
	return t.call(ctx, http.MethodPost, provider, endpoint, headers, payload, maxResponseBytes)
}

// getJSON reads the answer of a GET of a listing, with the same auth, redirect refusal, retries and error mapping as postJSON.
// The answer is capped at limit bytes: a larger one is an error, not a truncated list.
func (t *Transport) getJSON(ctx context.Context, provider models.Provider, endpoint string, headers map[string]string, limit int) ([]byte, error) {
	return t.call(ctx, http.MethodGet, provider, endpoint, headers, nil, limit)
}

// call sends one request, retrying as postJSON describes. A nil payload sends no body.
func (t *Transport) call(ctx context.Context, method string, provider models.Provider, endpoint string, headers map[string]string, payload []byte, limit int) ([]byte, error) {
	scrub := newScrubber(provider, endpoint)
	var last error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		raw, result := t.attempt(ctx, provider, scrub, method, endpoint, headers, payload, limit)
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

// redirectRecorder takes the Location of a 3xx answer out of the response before http.Client reads it. The client would
// otherwise parse the Location first, and fail on an invalid one before it asks the redirect policy, so the status would
// be lost. The recorder keeps the Location for the error; the client then sees a redirect without a target and returns the
// answer as it is, so nothing is followed.
type redirectRecorder struct {
	next     http.RoundTripper
	location string
}

// RoundTrip runs the request on the next transport and records the Location of a 3xx answer. It is called on the goroutine
// of the client call, so location needs no lock.
func (r *redirectRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("round trip: %w", err)
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		r.location = resp.Header.Get("Location")
		resp.Header.Del("Location")
	}
	return resp, nil
}

// base is the transport the client would use: the one it carries, or the default one.
func (t *Transport) base() http.RoundTripper {
	if t.client.Transport != nil {
		return t.client.Transport
	}
	return http.DefaultTransport
}

func (t *Transport) attempt(ctx context.Context, provider models.Provider, scrub scrubber, method string, endpoint string, headers map[string]string, payload []byte, limit int) ([]byte, attemptResult) {
	// connected turns true once the client has a connection, so a timeout before it is a dial or connect timeout.
	var connected atomic.Bool
	traced := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(traced, method, endpoint, body)
	if err != nil {
		return nil, attemptResult{err: scrub.wrap(berrors.ErrProviderRequest, err)}
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	if name, value := provider.AuthHeader(); name != "" {
		req.Header.Set(name, value)
	}

	recorder := &redirectRecorder{next: t.base()}
	client := *t.client
	client.Transport = recorder
	resp, err := client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, attemptResult{err: fmt.Errorf("provider call stopped: %w", ctxErr)}
		}
		return nil, attemptResult{err: scrub.wrap(berrors.ErrProviderRequest, err), retryable: !isTimeout(err) || !connected.Load()}
	}
	// A close error after the answer was read changes nothing for the caller, so it is not reported.
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, attemptResult{err: scrub.wrap(berrors.ErrProviderRequest, err), retryable: ctx.Err() == nil && !isTimeout(err)}
	}
	if len(raw) > limit {
		return nil, attemptResult{err: fmt.Errorf("%w: the answer is larger than %d bytes", berrors.ErrProviderResponse, limit)}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return raw, attemptResult{}
	}
	message := truncateText(scrub.text(string(raw)), maxProviderText)
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		message = redirectNote(scrub, req.URL, recorder.location, message)
	}
	statusErr := &berrors.ProviderStatusError{
		Status:  resp.StatusCode,
		Message: message,
	}
	return nil, attemptResult{
		err:        statusErr,
		retryable:  resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500,
		retryAfter: retryAfter(resp.Header.Get("Retry-After")),
	}
}

// redirectNote is the message of a 3xx answer. The redirect is refused, and the message says so and names where the base
// URL should move: the Location target, reduced to scheme, host and path, scrubbed and truncated. A missing or invalid
// Location says that instead. body is the provider's own text, already scrubbed and truncated.
func redirectNote(scrub scrubber, sent *url.URL, location string, body string) string {
	note := "the provider answered with a redirect, which is not followed: "
	if target, ok := redirectTarget(sent, location); ok {
		note += "update the base URL of the provider to " + truncateText(scrub.text(target), maxRedirectTarget)
	} else {
		note += "its Location header is missing or invalid: check the base URL of the provider"
	}
	if body != "" {
		note += ": " + body
	}
	return note
}

// redirectTarget resolves a Location against the URL that was sent and keeps only its scheme, host and path, so no userinfo
// and no query is ever named. It fails when the Location is missing, does not parse, or names no http or https host.
func redirectTarget(sent *url.URL, location string) (string, bool) {
	if strings.TrimSpace(location) == "" {
		return "", false
	}
	ref, err := url.Parse(location)
	if err != nil {
		return "", false
	}
	target := sent.ResolveReference(ref)
	if (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return "", false
	}
	return target.Scheme + "://" + target.Host + target.EscapedPath(), true
}

// isTimeout reports whether err is a timeout: a deadline of the HTTP client or of a dial, or a context deadline. Whether
// it is retried depends on whether a connection was made, see postJSON.
func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// scrubber removes the credential, in every form a server might echo it, and reduces the endpoint to scheme, host and
// path. It is one replacer, so every occurrence is replaced in a single pass and replaced text is never scanned again.
type scrubber struct {
	replacer *strings.Replacer
}

func newScrubber(provider models.Provider, endpoint string) scrubber {
	formPairs := replacementPairs(secretForms(provider.Secret()))
	var pairs []string
	if endpoint != "" {
		// The reduced endpoint is scrubbed too, because its path may carry the credential.
		safe := strings.NewReplacer(formPairs...).Replace(safeEndpoint(endpoint))
		pairs = append(pairs, endpoint, safe)
	}
	pairs = append(pairs, formPairs...)
	return scrubber{replacer: strings.NewReplacer(pairs...)}
}

// text returns msg without the credential and with the endpoint reduced to scheme, host and path.
func (s scrubber) text(msg string) string {
	return s.replacer.Replace(msg)
}

// wrap keeps the sentinel and the scrubbed text of err. The chain of err is dropped on purpose: net/http errors print
// URLs and can print more.
func (s scrubber) wrap(sentinel error, err error) error {
	return fmt.Errorf("%w: %s", sentinel, s.text(err.Error()))
}

func replacementPairs(forms []string) []string {
	pairs := make([]string, 0, 2*len(forms))
	for _, form := range forms {
		pairs = append(pairs, form, redacted)
	}
	return pairs
}

// secretForms lists the secret as it can appear in text, longest first, so a shorter form never splits a longer one.
//
// The forms are: the raw secret; the query and the path escape, with uppercase and with lowercase hex ("%2F" and "%2f");
// the "Bearer " prefix; the upper and the lower case; the JSON string, with and without HTML escaping, with and without the
// \/ escape of every slash, each with its non-ASCII runes escaped in both hex cases; the \u escape, in both hex cases, of
// every quote, <, >, & and non-ASCII rune of the raw secret; the HTML entities of &, <, >, ", ' (&amp; &lt; &gt; &quot; &#39;); and base64 of the secret,
// in the standard and URL-safe alphabets, padded and unpadded, of the secret alone, of ":secret" and of "secret:" (the
// Basic auth credentials with an empty user, or with the secret as the user), with and without the "Basic " prefix.
//
// The count is fixed: at most 43 forms for any secret, whatever its length. Only the length of each form grows with the
// secret, so the replacer grows linearly with it.
//
// Not covered, on purpose: Basic auth with any other user name, base32 and hex encodings, percent escapes of other bytes,
// other JSON escapes (\b, \f, \t, \r and control characters), numeric HTML references, and an echo split or re-chunked into
// pieces. A form is replaced only when the server echoes it whole.
func secretForms(secret string) []string {
	if secret == "" {
		return nil
	}
	candidates := []string{
		secret,
		url.QueryEscape(secret), lowerPercentHex(url.QueryEscape(secret)),
		url.PathEscape(secret), lowerPercentHex(url.PathEscape(secret)),
		"Bearer " + secret,
		strings.ToUpper(secret), strings.ToLower(secret),
		htmlEscape(secret),
	}
	for _, escapeHTML := range []bool{true, false} {
		encoded := jsonString(secret, escapeHTML)
		for _, form := range []string{encoded, strings.ReplaceAll(encoded, "/", `\/`)} {
			candidates = append(candidates, form, escapeRunes(form, false, isNonASCII), escapeRunes(form, true, isNonASCII))
		}
	}
	isSpecial := func(r rune) bool { return isNonASCII(r) || strings.ContainsRune(`"<>&`, r) }
	candidates = append(candidates, escapeRunes(secret, false, isSpecial), escapeRunes(secret, true, isSpecial))
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
		candidates = append(candidates, encoding.EncodeToString([]byte(secret)))
		for _, credential := range []string{":" + secret, secret + ":"} {
			encoded := encoding.EncodeToString([]byte(credential))
			candidates = append(candidates, encoded, "Basic "+encoded)
		}
	}

	seen := map[string]bool{}
	forms := make([]string, 0, len(candidates))
	for _, form := range candidates {
		// An empty form would make the replacer insert the redaction at every position, so it is never kept.
		if form != "" && !seen[form] {
			seen[form] = true
			forms = append(forms, form)
		}
	}
	sort.SliceStable(forms, func(i, j int) bool { return len(forms[i]) > len(forms[j]) })
	return forms
}

// jsonString is the body of the JSON string of text, without its quotes, with or without HTML escaping.
func jsonString(text string, escapeHTML bool) string {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(escapeHTML)
	if err := encoder.Encode(text); err != nil {
		return ""
	}
	encoded := strings.TrimSpace(buf.String())
	return strings.TrimSuffix(strings.TrimPrefix(encoded, `"`), `"`)
}

// htmlEscape writes the HTML entities of the characters an HTML page or a template escapes.
func htmlEscape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;").Replace(text)
}

// lowerPercentHex lowercases the hex digits of every percent escape of an escaped text ("%2F" becomes "%2f").
func lowerPercentHex(escaped string) string {
	var b strings.Builder
	for i := 0; i < len(escaped); i++ {
		if escaped[i] == '%' && i+2 < len(escaped) {
			b.WriteByte('%')
			b.WriteString(strings.ToLower(escaped[i+1 : i+3]))
			i += 2
			continue
		}
		b.WriteByte(escaped[i])
	}
	return b.String()
}

func isNonASCII(r rune) bool { return r >= utf8.RuneSelf }

// escapeRunes writes every rune that match accepts as its JSON \u escape (a surrogate pair above U+FFFF), with lowercase
// or uppercase hex, and every other rune as it is.
func escapeRunes(text string, upper bool, match func(rune) bool) string {
	format := `\u%04x`
	if upper {
		format = `\u%04X`
	}
	var b strings.Builder
	for _, r := range text {
		if !match(r) {
			b.WriteRune(r)
			continue
		}
		for _, unit := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&b, format, unit)
		}
	}
	return b.String()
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
