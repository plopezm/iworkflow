package ews

import (
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/Azure/go-ntlmssp"
)

const (
	// maxEnvelopeBytes caps a request body the transport buffers for replay and a response the adapter reads.
	maxEnvelopeBytes = 8 << 20
	// maxChallengeBodyBytes caps how much of a 401 is read to free its connection before the next handshake step.
	maxChallengeBodyBytes = 64 << 10
)

var (
	errNotHTTPS        = errors.New("credentials are only sent over https")
	errCrossHost       = errors.New("credentials are bound to another host")
	errRequestTooLarge = errors.New("the request body is too large to replay")
)

// hostPinner is implemented by the transport of NewPasswordTransport. NewMail binds it to the EWS host before any
// request, so the first host the client is used with is the configured one.
type hostPinner interface {
	pinHost(key string) error
}

// passwordTransport authenticates every request with the user's password, negotiating NTLM or Basic with the server.
// It refuses non-https requests and binds the credentials to the first host it sends to (see pinHost).
type passwordTransport struct {
	mu         sync.Mutex
	host       string
	username   string
	password   string
	negotiator ntlmssp.Negotiator
}

// NewPasswordTransport returns a transport that authenticates requests with the user name and password, using NTLM
// or Basic whichever the server offers. Credentials are only sent over https, only to the host the transport was
// first used with, and only after the server asks for them. A nil base uses a clone of http.DefaultTransport.
//
// NTLM ties the authentication to one connection, so when base is an *http.Transport the returned transport clones it
// and allows one connection per host with keep-alives on, and disables HTTP/2 (NTLM does not work over it). Any other
// base must keep its own connection to the host to a single one.
func NewPasswordTransport(base http.RoundTripper, username string, password string) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	if t, ok := base.(*http.Transport); ok {
		base = singleConnection(t)
	}
	return &passwordTransport{
		username: username,
		password: password,
		negotiator: ntlmssp.Negotiator{
			RoundTripper:   drainChallenges{base: base},
			AllowBasicAuth: true,
		},
	}
}

func singleConnection(t *http.Transport) *http.Transport {
	clone := t.Clone()
	clone.MaxConnsPerHost = 1
	clone.DisableKeepAlives = false
	clone.ForceAttemptHTTP2 = false
	clone.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	return clone
}

// RoundTrip sends req with the credentials. The negotiation holds the lock, so no other request can take the connection
// between the steps of one handshake.
func (p *passwordTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL == nil || req.URL.Scheme != "https" || req.URL.Hostname() == "" {
		closeRequestBody(req)
		return nil, errNotHTTPS
	}
	buffered, err := bufferBody(req)
	if err != nil {
		closeRequestBody(req)
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.pinLocked(authority(req.URL)); err != nil {
		closeRequestBody(buffered)
		return nil, err
	}
	buffered.SetBasicAuth(p.username, p.password)
	resp, err := p.negotiator.RoundTrip(buffered)
	if err != nil {
		return nil, fmt.Errorf("the request to the EWS endpoint failed: %w", err)
	}
	return resp, nil
}

// pinHost binds the transport to key ("host:port") for good, or fails when it is bound to another one.
func (p *passwordTransport) pinHost(key string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pinLocked(key)
}

func (p *passwordTransport) pinLocked(key string) error {
	if p.host == "" {
		p.host = key
		return nil
	}
	if p.host != key {
		return errCrossHost
	}
	return nil
}

// bufferBody copies the body into memory so every step of the handshake can send it again. The original body is closed.
func bufferBody(req *http.Request) (*http.Request, error) {
	if req.Body == nil || req.Body == http.NoBody {
		return req.Clone(req.Context()), nil
	}
	defer func() { _ = req.Body.Close() }() // the RoundTripper contract: the body is consumed and closed here
	data, err := io.ReadAll(io.LimitReader(req.Body, maxEnvelopeBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read the request body: %w", err)
	}
	if len(data) > maxEnvelopeBytes {
		return nil, errRequestTooLarge
	}
	clone := req.Clone(req.Context())
	clone.Body = io.NopCloser(bytes.NewReader(data))
	clone.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
	clone.ContentLength = int64(len(data))
	return clone, nil
}

func closeRequestBody(req *http.Request) {
	if req.Body != nil {
		_ = req.Body.Close() // the RoundTripper contract: the body is closed even when the request is refused
	}
}

// drainChallenges reads the body of each 401 into memory before returning it. The negotiator sends the next step of the
// handshake on the same connection; an unread body would keep that connection busy and, with one connection per host,
// block it. The copy stays readable, because the negotiator may return a 401 as the final answer.
type drainChallenges struct {
	base http.RoundTripper
}

func (d drainChallenges) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := d.base.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("the request to the EWS endpoint failed: %w", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxChallengeBodyBytes))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, fmt.Errorf("cannot read the challenge: %w", readErr)
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return resp, nil
}

// authority is the host and port of u, lower-cased, with the https default port made explicit, so that "host" and
// "host:443" are the same destination.
func authority(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		port = "443"
	}
	return host + ":" + port
}
