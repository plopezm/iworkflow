package msgraph_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
)

// recorded is one request as the stand-in Graph server received it.
type recorded struct {
	Method string
	URL    *url.URL
	Header http.Header
	Body   string
}

// recorder keeps every request a test server received. It is safe for the server goroutines.
type recorder struct {
	mu   sync.Mutex
	reqs []recorded
}

func (rec *recorder) add(r *http.Request, body []byte) {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	rec.reqs = append(rec.reqs, recorded{Method: r.Method, URL: r.URL, Header: r.Header.Clone(), Body: string(body)})
}

func (rec *recorder) all() []recorded {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]recorded(nil), rec.reqs...)
}

// newGraph starts an HTTPS stand-in for Microsoft Graph and returns the authenticated client for it.
func newGraph(t *testing.T, rec *recorder, handler http.HandlerFunc) (*httptest.Server, *http.Client) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		rec.add(r, body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, authenticated(srv.Client())
}

// authenticated stamps every request with a bearer token, as the real provider client does.
func authenticated(c *http.Client) *http.Client {
	c.Transport = bearerTransport{base: c.Transport}
	return c
}

type bearerTransport struct {
	base http.RoundTripper
}

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header.Set("Authorization", "Bearer test-token")
	return b.base.RoundTrip(clone)
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// wireRecipient, wireMessage mirror the Graph JSON the adapter must send, so tests check the wire shape.
type wireRecipient struct {
	EmailAddress struct {
		Address string `json:"address"`
	} `json:"emailAddress"`
}

type wireMessage struct {
	Subject string `json:"subject"`
	Body    struct {
		ContentType string `json:"contentType"`
		Content     string `json:"content"`
	} `json:"body"`
	ToRecipients  []wireRecipient `json:"toRecipients"`
	CcRecipients  []wireRecipient `json:"ccRecipients"`
	BccRecipients []wireRecipient `json:"bccRecipients"`
}

func addresses(list []wireRecipient) []string {
	out := make([]string, 0, len(list))
	for _, r := range list {
		out = append(out, r.EmailAddress.Address)
	}
	return out
}
