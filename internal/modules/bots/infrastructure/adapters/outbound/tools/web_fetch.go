package tools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"

	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Settings of web_fetch.
const (
	// webAccept is the Accept header: pages first, then anything else a server may send.
	webAccept string = "text/html, text/plain, application/json, application/xml;q=0.9, */*;q=0.1"
	// webErrorBody is how much of an error page appears in the error text.
	webErrorBody int = 200
	// webMaxRedirects is the redirect limit the network guard enforces; the message names it.
	webMaxRedirects int = 5
)

// webFetcher reads pages through the network guard. It builds a guard per call, because the exceptions belong to the bot
// that asks, and it sends no cookies and no credentials of any kind.
type webFetcher struct {
	exceptions outbound.FetchExceptions
	opts       []netguard.Option
	gate       webGate
}

// page is a page read through the guard: its address after redirects, its text (HTML converted to readable text), and
// whether its body was cut at the byte limit.
type page struct {
	URL       string
	Text      string
	Truncated bool
}

// fetch GETs rawURL for the bot and returns the page as text inside the untrusted wrapper. limit is the most body bytes
// read; a longer body is cut and the result says so.
func (f webFetcher) fetch(ctx context.Context, botID string, rawURL string, limit int) (string, error) {
	p, err := f.read(ctx, botID, rawURL, limit)
	if err != nil {
		return "", err
	}
	out := wrapUntrusted(p.URL, p.Text)
	if p.Truncated {
		out += fmt.Sprintf("\n[truncated: the page has more than %d bytes and only the first %d are shown; pass a larger max_bytes, up to %d, to read more]", limit, limit, webMaxBytes)
	}
	return out, nil
}

// read is the guarded GET behind fetch: every check of the request, its redirects and its body happens here, and the page
// comes back unwrapped. Knowledge ingestion reads its web pages through it too, so both paths keep the same protections.
func (f webFetcher) read(ctx context.Context, botID string, rawURL string, limit int) (page, error) {
	target, err := url.Parse(rawURL)
	if err != nil {
		return page{}, fmt.Errorf("the URL is not valid: %w", err)
	}
	if scheme := strings.ToLower(target.Scheme); scheme != "http" && scheme != "https" {
		return page{}, fmt.Errorf("only http and https URLs can be fetched, not %q", target.Scheme)
	}
	if target.Host == "" {
		return page{}, errors.New("the URL has no host")
	}
	if target.User != nil {
		// Go would turn userinfo into a Basic Authorization header, and the page would never be asked for it.
		return page{}, errors.New("URLs with embedded credentials are not allowed")
	}
	x, _, err := f.gate.begin(ctx, botID, http.MethodGet, target, requestDetail{accept: webAccept})
	if err != nil {
		return page{}, err
	}

	client := netguard.NewClient(netguard.Policy{Allow: f.allowFor(ctx, botID)}, append([]netguard.Option{netguard.WithoutKeepAlives()}, f.opts...)...)
	defer client.CloseIdleConnections()
	limitedRedirects := false
	checkRedirect := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := checkRedirect(req, via); err != nil {
			limitedRedirects = true
			return err
		}
		// A redirect to an address the conversation has not seen needs its own permission before it is requested.
		if err := x.hop(req.Context(), req, requestDetail{accept: webAccept}); err != nil {
			return err
		}
		return nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return page{}, fmt.Errorf("build the request: %w", err)
	}
	req.Header.Set("User-Agent", webUserAgent)
	req.Header.Set("Accept", webAccept)
	resp, err := client.Do(req)
	if err != nil {
		var refused refusal
		if errors.As(err, &refused) {
			return page{}, refused
		}
		return page{}, fetchFailure(err, limitedRedirects)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return page{}, statusFailure(resp)
	}
	mediaType, err := textMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		return page{}, err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return page{}, errors.New("the page body could not be read")
	}
	truncated := len(data) > limit
	if truncated {
		data = data[:limit]
	}
	text := strings.ToValidUTF8(string(data), "�")
	finalURL := resp.Request.URL.String()
	if mediaType == "text/html" || mediaType == "application/xhtml+xml" {
		text = htmlToText(text, finalURL)
	}
	return page{URL: finalURL, Text: text, Truncated: truncated}, nil
}

// allowFor returns the network guard's exceptions for the bot. A bot without a list gets none.
func (f webFetcher) allowFor(ctx context.Context, botID string) []netguard.Allow {
	if f.exceptions == nil {
		return nil
	}
	listed := f.exceptions.AllowedFor(ctx, botID)
	out := make([]netguard.Allow, 0, len(listed))
	for _, exception := range listed {
		out = append(out, netguard.Allow{Host: exception.Host, Port: exception.Port})
	}
	return out
}

// fetchFailure is the model-facing error for a request that did not get a response. It never shows an address: a
// resolved internal address would tell the model about the network.
func fetchFailure(err error, limitedRedirects bool) error {
	var netErr net.Error
	switch {
	case errors.Is(err, netguard.ErrBlockedDestination):
		return errors.New("the destination of this URL is blocked: it is local or private and the bot has no exception for it; do not retry this URL")
	case errors.Is(err, netguard.ErrScheme):
		return errors.New("only http and https URLs can be fetched")
	case limitedRedirects:
		return fmt.Errorf("the page redirected more than %d times; do not retry this URL", webMaxRedirects)
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return errors.New("the page did not respond in time")
	}
	return errors.New("could not reach the page: the request failed")
}

// statusFailure is the model-facing error for a non-2xx reply: the status and at most 200 characters of the error page,
// which is untrusted and so wrapped like any other web content.
func statusFailure(resp *http.Response) error {
	message := fmt.Sprintf("the page returned HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return errors.New(message)
	}
	snippet := clipRunes(strings.ToValidUTF8(string(raw), "�"), webErrorBody)
	if snippet != "" {
		message += "\n" + wrapUntrusted(resp.Request.URL.String(), snippet)
	}
	return errors.New(message)
}

// textMediaType returns the media type of a reply when it is text a reader can use: text/*, JSON, XML or XHTML. Any
// other type, or a missing one, is refused before the body is read.
func textMediaType(header string) (string, error) {
	mediaType, _, err := mime.ParseMediaType(header)
	if err != nil || mediaType == "" {
		return "", errors.New("the page has no usable content type; only text, JSON and XML pages can be read")
	}
	if strings.HasPrefix(mediaType, "text/") || mediaType == "application/json" || mediaType == "application/xml" || mediaType == "application/xhtml+xml" {
		return mediaType, nil
	}
	return "", fmt.Errorf("the page is %s, which is not text; only text, JSON and XML pages can be read", mediaType)
}
