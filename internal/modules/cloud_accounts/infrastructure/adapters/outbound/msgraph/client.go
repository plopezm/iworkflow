// Package msgraph adapts Microsoft Graph to the mail and files ports of the cloud accounts facade. Personal Microsoft
// accounts and work or school accounts share the /me endpoints used here.
//
// The http.Client given to the constructors already authenticates its requests. A copy of it never follows redirects,
// so the credential is not sent to any host a redirect points at. The one redirect that is followed is the
// pre-authenticated download URL of a file, fetched with a plain client that carries no credential.
package msgraph

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/transmit"
)

const (
	defaultBaseURL = "https://graph.microsoft.com/v1.0"
	// maxResponseBytes bounds one JSON response, a message with its body included.
	maxResponseBytes int64 = 8 << 20
	// maxDrainBytes bounds what is read from a response that is discarded.
	maxDrainBytes int64 = 64 << 10
	// downloadTimeout bounds one file download from the pre-authenticated host.
	downloadTimeout = 2 * time.Minute
)

// api performs authenticated calls against one Graph base URL.
type api struct {
	client *http.Client
	base   string
	// err is a configuration failure, returned by every call.
	err error
}

// call describes one request. conflict, when set, is returned for a 409 response instead of the generic provider error.
type call struct {
	method   string
	path     string
	query    url.Values
	body     []byte
	header   http.Header
	next     string // server-given absolute URL replacing path and query; the caller validates it
	conflict error
	// sends marks a send: an outcome the adapter cannot confirm is errors.ErrSendOutcomeUnknown, not a provider failure.
	sends bool
	out   any
}

func newAPI(client *http.Client, baseURL string) api {
	base, err := resolveBase(baseURL)
	if err == nil && client == nil {
		err = fmt.Errorf("%w: no authenticated http client", cerrors.ErrProvider)
	}
	a := api{base: base, err: err}
	if client != nil {
		authenticated := *client
		authenticated.CheckRedirect = refuseRedirects
		a.client = &authenticated
	}
	return a
}

// exec runs one call and decodes its JSON response into c.out when that is set.
func (a api) exec(ctx context.Context, c call) error {
	if a.err != nil {
		return a.err
	}
	resp, err := a.send(ctx, a.client, c)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }() // the close error changes nothing once the body was read
	defer discard(resp.Body)
	if err := checkStatus(resp.StatusCode, c.conflict); err != nil {
		if c.sends && resp.StatusCode >= http.StatusInternalServerError {
			return transmit.Unknown(ctx, fmt.Sprintf("HTTP %d", resp.StatusCode)) //nolint:wrapcheck // the unknown-outcome error is the whole message the caller shows, so it passes through unchanged
		}
		return err
	}
	if c.out == nil {
		return nil
	}
	data, err := readBounded(resp.Body, maxResponseBytes)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, c.out); err != nil {
		return fmt.Errorf("%w: unexpected response", cerrors.ErrProvider)
	}
	return nil
}

// send builds the request from escaped path segments and an encoded query, so user input cannot change its shape.
func (a api) send(ctx context.Context, client *http.Client, c call) (*http.Response, error) {
	target := c.next
	if target == "" {
		target = a.base + c.path
		if len(c.query) > 0 {
			target += "?" + c.query.Encode()
		}
	}
	tracked, tracker := transmit.Track(ctx)
	req, err := http.NewRequestWithContext(tracked, c.method, target, bytes.NewReader(c.body))
	if err != nil {
		return nil, fmt.Errorf("%w: building the request", cerrors.ErrProvider)
	}
	for name, values := range c.header {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		if c.sends && tracker.Sent() {
			return nil, transmit.Unknown(ctx, "the request was sent and no reply came back") //nolint:wrapcheck // the unknown-outcome error is the whole message the caller shows, so it passes through unchanged
		}
		return nil, providerError(err)
	}
	return resp, nil
}

// checkStatus maps a response status to a domain error. Response bodies and headers never reach the error.
func checkStatus(code int, conflict error) error {
	switch {
	case code >= 200 && code < 300:
		return nil
	case code == http.StatusUnauthorized, code == http.StatusForbidden:
		return fmt.Errorf("%w: HTTP %d", cerrors.ErrUnauthorized, code)
	case code == http.StatusNotFound:
		return fmt.Errorf("%w: HTTP %d", cerrors.ErrNotFound, code)
	case code == http.StatusConflict && conflict != nil:
		return conflict
	default:
		return fmt.Errorf("%w: HTTP %d", cerrors.ErrProvider, code)
	}
}

// providerError keeps the cause of a transport failure but drops the URL, which can carry a pre-authenticated token.
func providerError(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	return fmt.Errorf("%w: request failed: %w", cerrors.ErrProvider, err)
}

// readBounded reads at most limit bytes and fails with ErrTooLarge when there are more.
func readBounded(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: reading the response: %w", cerrors.ErrProvider, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: the response exceeds %d bytes", cerrors.ErrTooLarge, limit)
	}
	return data, nil
}

// discard reads the rest of a response body, bounded, so its connection can be reused. Errors change nothing here.
func discard(body io.Reader) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxDrainBytes))
}

func refuseRedirects(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// resolveBase accepts only an https base URL without credentials, query or fragment, so tokens never travel in clear.
func resolveBase(raw string) (string, error) {
	if raw == "" {
		raw = defaultBaseURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%w: the Graph base URL must be an https URL without credentials, query or fragment", cerrors.ErrProvider)
	}
	return strings.TrimRight(raw, "/"), nil
}

func clampLimit(limit int) int {
	switch {
	case limit < 1:
		return 1
	case limit > models.MaxSearchResults:
		return models.MaxSearchResults
	default:
		return limit
	}
}

// parseTime reads a Graph timestamp. A malformed one is reported as unknown (zero), not as a failed call.
func parseTime(value string) time.Time {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}
	}
	return t
}
