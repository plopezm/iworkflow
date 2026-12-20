// Package netguard builds HTTP clients that cannot be steered into the local machine or its private networks.
//
// The check runs where the connection is made, on the address that is about to be dialed, so a redirect, a name
// that resolves to a private address, a numeric spelling of loopback or an IPv6 form of an IPv4 address all meet
// the same test. The exceptions are exact hosts, never "all private ranges".
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// ErrBlockedDestination is returned when the destination is local or private and no exception covers it.
var ErrBlockedDestination error = errors.New("destination is local or private and not allowed")

// ErrScheme is returned for any scheme other than http and https.
var ErrScheme error = errors.New("only http and https are allowed")

const (
	maxRedirects       int           = 5
	requestTimeout     time.Duration = 30 * time.Second
	dialTimeout        time.Duration = 10 * time.Second
	handshakeTimeout   time.Duration = 10 * time.Second
	responseHeaderWait time.Duration = 20 * time.Second
)

// Allow is one exception: a host (a name or an IP literal, compared exactly) and optionally one port.
type Allow struct {
	Host string
	// Port restricts the exception to one port; zero means any port of that host.
	Port int
}

// Policy lists the exceptions to the default block.
type Policy struct {
	Allow []Allow
}

// LookupFunc resolves a host name to addresses.
type LookupFunc func(ctx context.Context, host string) ([]netip.Addr, error)

// DialFunc opens a connection to a literal address.
type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// Option customizes a client; used by tests to replace DNS and the network.
type Option func(*settings)

type settings struct {
	lookup LookupFunc
	dial   DialFunc
}

// WithLookup replaces the resolver.
func WithLookup(lookup LookupFunc) Option { return func(s *settings) { s.lookup = lookup } }

// WithDialer replaces the function that opens the connection.
func WithDialer(dial DialFunc) Option { return func(s *settings) { s.dial = dial } }

var blockedPrefixes []netip.Prefix = mustPrefixes(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	"192.88.99.0/24",
	"::/96", "::ffff:0:0:0/96", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "2001::/32", "2001:10::/28", "2001:db8::/32",
	"3fff::/20", "5f00::/16", "fec0::/10", "100::/64",
)

func mustPrefixes(values ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		out = append(out, netip.MustParsePrefix(value))
	}
	return out
}

// IsBlocked reports whether an address is loopback, private, link-local, multicast, unspecified, reserved or a
// transition form (NAT64, 6to4, Teredo) that can carry one of those.
func IsBlocked(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() || addr.IsLoopback() || addr.IsPrivate() || addr.IsUnspecified() || addr.IsMulticast() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() {
		return true
	}
	for _, prefix := range blockedPrefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// NewTransport returns a transport that checks every connection it opens. It ignores proxy settings from the
// environment: a proxy would connect on the client's behalf and skip the check.
func NewTransport(policy Policy, opts ...Option) *http.Transport {
	cfg := settings{lookup: defaultLookup}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.dial == nil {
		dialer := &net.Dialer{Timeout: dialTimeout}
		cfg.dial = dialer.DialContext
	}
	guard := &dialGuard{allow: normalizeAllow(policy.Allow), settings: cfg}
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           guard.dialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   handshakeTimeout,
		ResponseHeaderTimeout: responseHeaderWait,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
	}
}

// NewClient returns an HTTP client for untrusted destinations: http and https only, at most five redirects, and
// every connection, redirects included, checked against the policy.
func NewClient(policy Policy, opts ...Option) *http.Client {
	return &http.Client{
		Transport: schemeGuard{next: NewTransport(policy, opts...)},
		Timeout:   requestTimeout,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			return nil
		},
	}
}

type schemeGuard struct{ next http.RoundTripper }

// CloseIdleConnections lets http.Client.CloseIdleConnections reach the transport underneath.
func (g schemeGuard) CloseIdleConnections() {
	if closer, ok := g.next.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

func (g schemeGuard) RoundTrip(req *http.Request) (*http.Response, error) {
	if scheme := strings.ToLower(req.URL.Scheme); scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: %q", ErrScheme, req.URL.Scheme)
	}
	resp, err := g.next.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("guarded request: %w", err)
	}
	return resp, nil
}

func defaultLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("resolve %q: %w", host, err)
	}
	return addrs, nil
}

type dialGuard struct {
	allow []Allow
	settings
}

func normalizeAllow(rules []Allow) []Allow {
	out := make([]Allow, 0, len(rules))
	for _, rule := range rules {
		out = append(out, Allow{Host: normalizeHost(rule.Host), Port: rule.Port})
	}
	return out
}

func normalizeHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

func (g *dialGuard) allowed(host string, port int) bool {
	for _, rule := range g.allow {
		if rule.Host == host && (rule.Port == 0 || rule.Port == port) {
			return true
		}
	}
	return false
}

func (g *dialGuard) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	rawHost, rawPort, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("parse address %q: %w", address, err)
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil {
		return nil, fmt.Errorf("parse port %q: %w", rawPort, err)
	}
	host := normalizeHost(rawHost)
	exempt := g.allowed(host, port)

	addrs, err := g.resolve(ctx, host, exempt)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, addr := range addrs {
		conn, dialErr := g.dial(ctx, network, net.JoinHostPort(addr.String(), rawPort))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, fmt.Errorf("connect to %s: %w", address, lastErr)
}

// resolve returns the addresses to dial. Without an exception, every address of the name must be allowed: a name
// with one private address is refused whole, so the dial can never land on it.
func (g *dialGuard) resolve(ctx context.Context, host string, exempt bool) ([]netip.Addr, error) {
	if literal, err := netip.ParseAddr(host); err == nil {
		if !exempt && IsBlocked(literal) {
			return nil, fmt.Errorf("%w: %s", ErrBlockedDestination, host)
		}
		return []netip.Addr{literal.Unmap()}, nil
	}
	if !exempt && (looksNumeric(host) || isLocalName(host)) {
		return nil, fmt.Errorf("%w: %s", ErrBlockedDestination, host)
	}
	addrs, err := g.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("resolve %q: no addresses", host)
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, addr := range addrs {
		if !exempt && IsBlocked(addr) {
			return nil, fmt.Errorf("%w: %s resolves to %s", ErrBlockedDestination, host, addr)
		}
		out = append(out, addr.Unmap())
	}
	return out, nil
}

func isLocalName(host string) bool {
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

// looksNumeric catches the legacy IPv4 spellings (decimal, octal, hex, short forms) that some resolvers turn into
// an address and that netip does not parse: a name whose last label is all digits or starts with 0x.
func looksNumeric(host string) bool {
	last := host
	if i := strings.LastIndexByte(host, '.'); i >= 0 {
		last = host[i+1:]
	}
	if last == "" {
		return false
	}
	if strings.HasPrefix(last, "0x") {
		return true
	}
	for _, r := range last {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
