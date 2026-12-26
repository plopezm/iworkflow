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
)

const (
	gmailDefaultBaseURL = "https://gmail.googleapis.com"
	driveDefaultBaseURL = "https://www.googleapis.com"

	// maxResponseBytes bounds every JSON response, including full messages.
	maxResponseBytes int64 = 8 << 20
	// maxErrorBytes bounds the error body read to classify a 403.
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
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("%w: the request cannot be built", cerrors.ErrProvider)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("request stopped: %w", ctxErr)
		}
		return nil, fmt.Errorf("%w: the request failed", cerrors.ErrProvider)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, statusError(resp)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: the response cannot be read", cerrors.ErrProvider)
	}
	if int64(len(data)) > limit {
		return nil, errOverLimit
	}
	return data, nil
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
