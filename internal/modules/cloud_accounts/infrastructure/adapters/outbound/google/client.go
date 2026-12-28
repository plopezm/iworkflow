// Package google implements the cloud accounts mail and files ports over the Google REST APIs: Gmail v1 for mail and
// Drive v3 for files. The *http.Client given to the constructors already authenticates its requests; this package never
// handles tokens. Errors carry only the domain sentinel and the HTTP status, never response bodies or headers.
package google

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
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/transmit"
)

const (
	gmailDefaultBaseURL = "https://gmail.googleapis.com"
	driveDefaultBaseURL = "https://www.googleapis.com"

	// maxResponseBytes bounds every JSON response, including full messages.
	maxResponseBytes int64 = 8 << 20
	// maxErrorBytes bounds the error body read to classify a 403, and the reply of a send that is discarded.
	maxErrorBytes int64 = 64 << 10
	// defaultTimeout bounds calls made with a nil client.
	defaultTimeout = 60 * time.Second

	// insufficientPermissions is the Google reason for a token without the scope of the call.
	insufficientPermissions = "insufficientPermissions"
	maxSearchLimitMin       = 1
)

// errOverLimit means a response body exceeded the limit of its call. Callers map it to their own domain error.
var errOverLimit = errors.New("response over limit")

type apiClient struct {
	http    *http.Client
	baseURL string
}

func newAPIClient(client *http.Client, baseURL string, defaultBase string) apiClient {
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = defaultBase
	}
	return apiClient{http: client, baseURL: base}
}

// call sends one request and returns the body of a 2xx response, read at most limit bytes. A larger body yields
// errOverLimit. Any other status maps to a domain error.
func (c apiClient) call(ctx context.Context, method string, path string, query url.Values, contentType string, payload []byte, limit int64) ([]byte, error) {
	resp, err := c.exchange(ctx, method, path, query, contentType, payload, false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: the response cannot be read", cerrors.ErrProvider)
	}
	if int64(len(data)) > limit {
		return nil, errOverLimit
	}
	return data, nil
}

// send posts a message. A 2xx status is success whatever its body holds, so the body is only drained. A lost reply, a
// gateway status or a timeout after the request was written is errors.ErrSendOutcomeUnknown; a definite refusal is not.
func (c apiClient) send(ctx context.Context, path string, contentType string, payload []byte) error {
	resp, err := c.exchange(ctx, http.MethodPost, path, nil, contentType, payload, true)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBytes))
	return nil
}

// exchange sends one request and returns the response of a 2xx status; the caller closes its body. With sends set, an
// outcome the adapter cannot confirm is errors.ErrSendOutcomeUnknown.
func (c apiClient) exchange(ctx context.Context, method string, path string, query url.Values, contentType string, payload []byte, sends bool) (*http.Response, error) {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	tracked, tracker := transmit.Track(ctx)
	req, err := http.NewRequestWithContext(tracked, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("%w: the request cannot be built", cerrors.ErrProvider)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if sends && tracker.Sent() {
			return nil, transmit.Unknown(ctx, "the request was sent and no reply came back") //nolint:wrapcheck // the unknown-outcome error is the whole message the caller shows, so it passes through unchanged
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("request stopped: %w", ctxErr)
		}
		return nil, fmt.Errorf("%w: the request failed", cerrors.ErrProvider)
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		defer func() { _ = resp.Body.Close() }()
		if sends && resp.StatusCode >= http.StatusInternalServerError {
			return nil, transmit.Unknown(ctx, fmt.Sprintf("HTTP %d", resp.StatusCode)) //nolint:wrapcheck // the unknown-outcome error is the whole message the caller shows, so it passes through unchanged
		}
		return nil, statusError(resp)
	}
	return resp, nil
}

// statusError maps a failed status to the domain. It never includes the body or the headers.
func statusError(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return cerrors.ErrUnauthorized
	case http.StatusNotFound:
		return cerrors.ErrNotFound
	case http.StatusForbidden:
		if forbiddenReason(resp.Body) == insufficientPermissions {
			return cerrors.ErrUnauthorized
		}
	}
	return fmt.Errorf("%w: HTTP %d", cerrors.ErrProvider, resp.StatusCode)
}

// forbiddenReason reads the first Google error reason of a bounded 403 body.
func forbiddenReason(body io.Reader) string {
	var payload struct {
		Error struct {
			Errors []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	data, err := io.ReadAll(io.LimitReader(body, maxErrorBytes))
	if err != nil || json.Unmarshal(data, &payload) != nil || len(payload.Error.Errors) == 0 {
		return ""
	}
	return payload.Error.Errors[0].Reason
}

// decodeJSON parses a successful response. The error carries no part of the body.
func decodeJSON(data []byte, v any) error {
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%w: unexpected response", cerrors.ErrProvider)
	}
	return nil
}

// pathID escapes one id for a URL path. An empty id is refused so it cannot address a collection.
func pathID(id string) (string, error) {
	if id == "" {
		return "", cerrors.ErrNotFound
	}
	return url.PathEscape(id), nil
}

// clampLimit keeps a requested search size in 1..models.MaxSearchResults.
func clampLimit(limit int, max int) int {
	if limit < maxSearchLimitMin {
		return maxSearchLimitMin
	}
	if limit > max {
		return max
	}
	return limit
}
