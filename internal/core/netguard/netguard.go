// Package netguard builds HTTP clients that cannot be steered into the local machine or its private networks.
//
// The check runs where the connection is made, on the address that is about to be dialed, so a redirect, a name
// that resolves to a private address, a numeric spelling of loopback or an IPv6 form of an IPv4 address all meet
// the same test. The exceptions are exact hosts, never "all private ranges".
package netguard

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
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

// Policy lists the destinations a client may reach beyond the default block.
//
//   - Allow lists exceptions: a host (and optionally one port) on a private network. An exception never reaches the
//     machine itself: loopback, unspecified, link-local and the machine's own addresses stay blocked, and so does a name
//     that resolves to one of them, at dial time too.
//   - Pinned lists endpoints the caller configured itself, such as the address of a search service. They may be any
//     address, loopback included, and nothing else is reachable through them.
type Policy struct {
	Allow  []Allow
	Pinned []Allow
}

// LookupFunc resolves a host name to addresses.
type LookupFunc func(ctx context.Context, host string) ([]netip.Addr, error)

// DialFunc opens a connection to a literal address.
type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// LocalAddrsFunc returns the addresses of this machine (its interfaces).
type LocalAddrsFunc func() ([]netip.Addr, error)

// Option customizes a client; used by tests to replace DNS, the network and the machine's own addresses.
type Option func(*settings)

type settings struct {
	lookup     LookupFunc
	dial       DialFunc
	localAddrs LocalAddrsFunc
	// noKeepAlives gives every request its own connection (see WithoutKeepAlives).
	noKeepAlives bool
}

// WithoutKeepAlives makes every request of the client open its own connection, and none reuses an idle one. The transport
// repeats an idempotent request whose reused connection drops before an answer; with a redirect that is the request to the
// next address sent again, so a single approval would send it twice. The client also speaks HTTP/1.1 only: an HTTP/2 stream
// the server refuses is sent again by the client on its own, and the same request would reach the server hundreds of times.
// Only the bots' web tools use it.
func WithoutKeepAlives() Option { return func(s *settings) { s.noKeepAlives = true } }

// WithLocalAddrs replaces the reader of this machine's addresses.
func WithLocalAddrs(fn LocalAddrsFunc) Option { return func(s *settings) { s.localAddrs = fn } }

// CheckException reports whether host may be stored as an exception: it resolves like a dial would, and it names no
// destination an exception never reaches (see Policy). It runs when the exception is saved, so a bad one is refused
// before it exists; the dial checks the same rules again. A name that does not resolve is refused too.
func CheckException(ctx context.Context, host string, opts ...Option) error {
	cfg := settings{lookup: defaultLookup, localAddrs: interfaceAddrs}
	for _, opt := range opts {
		opt(&cfg)
	}
	host = normalizeHost(host)
	if host == "" {
		return errors.New("the host is empty")
	}
	guard := &dialGuard{settings: cfg}
	if _, err := guard.resolve(ctx, host, false, true); err != nil {
		return fmt.Errorf("check host %q: %w", host, err)
	}
	return nil
}

// WithLookup replaces the resolver.
func WithLookup(lookup LookupFunc) Option { return func(s *settings) { s.lookup = lookup } }

// WithDialer replaces the function that opens the connection.
func WithDialer(dial DialFunc) Option { return func(s *settings) { s.dial = dial } }

var blockedPrefixes []netip.Prefix = mustPrefixes(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	"192.88.99.0/24",
	"::/96", "::ffff:0:0:0/96", "64:ff9b:1::/48", "2001::/32", "2001:10::/28", "2001:db8::/32",
	"3fff::/20", "5f00::/16", "fec0::/10", "100::/64",
)

// refusedPrefixes are the translated prefixes that no exception reaches, whatever address they carry. The local-use NAT64
// prefix (RFC 8215) names private networks, and a Teredo address (RFC 4380) hides the IPv4 address of its client in a form
// that is not judged here. Both fail closed.
var refusedPrefixes []netip.Prefix = mustPrefixes("64:ff9b:1::/48", "2001::/32")

// wellKnownNAT64 is the NAT64 prefix of public networks (RFC 6052): the IPv4 address is the last four bytes.
var wellKnownNAT64 netip.Prefix = netip.MustParsePrefix("64:ff9b::/96")

// sixToFour is the 6to4 prefix (RFC 3056): the IPv4 address follows the prefix.
var sixToFour netip.Prefix = netip.MustParsePrefix("2002::/16")

// embeddedIPv4 returns the IPv4 address that a translated IPv6 address carries (NAT64 or 6to4). A translated address is
// judged by that address: it reaches what the IPv4 address reaches, and nothing more. The local-use NAT64 prefix carries no
// judgement of its own and is refused outright (see hardBlocked).
func embeddedIPv4(addr netip.Addr) (netip.Addr, bool) {
	if !addr.Is6() {
		return netip.Addr{}, false
	}
	raw := addr.As16()
	switch {
	case wellKnownNAT64.Contains(addr):
		return netip.AddrFrom4([4]byte{raw[12], raw[13], raw[14], raw[15]}), true
	case sixToFour.Contains(addr):
		return netip.AddrFrom4([4]byte{raw[2], raw[3], raw[4], raw[5]}), true
	}
	return netip.Addr{}, false
}

// ipv4Compatible returns the IPv4 address that a deprecated IPv4-compatible address (::/96, such as ::127.0.0.1) carries. It is
// judged by that address as well, so an exception on the compatible form never reaches what the IPv4 address does not.
func ipv4Compatible(addr netip.Addr) (netip.Addr, bool) {
	if !addr.Is6() {
		return netip.Addr{}, false
	}
	raw := addr.As16()
	for _, b := range raw[:12] {
		if b != 0 {
			return netip.Addr{}, false
		}
	}
	return netip.AddrFrom4([4]byte{raw[12], raw[13], raw[14], raw[15]}), true
}

func mustPrefixes(values ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		out = append(out, netip.MustParsePrefix(value))
	}
	return out
}

// IsBlocked reports whether an address is loopback, private, link-local, multicast, unspecified or reserved. A NAT64 or
// 6to4 address is blocked when the IPv4 address it carries is.
func IsBlocked(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if v4, ok := embeddedIPv4(addr); ok {
		return IsBlocked(v4)
	}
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
	cfg := settings{lookup: defaultLookup, localAddrs: interfaceAddrs}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.dial == nil {
		dialer := &net.Dialer{Timeout: dialTimeout}
		cfg.dial = dialer.DialContext
	}
	guard := &dialGuard{allow: normalizeAllow(policy.Allow), pinned: normalizeAllow(policy.Pinned), settings: cfg}
	transport := &http.Transport{
		Proxy:                 nil,
		DisableKeepAlives:     cfg.noKeepAlives,
		DialContext:           guard.dialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   handshakeTimeout,
		ResponseHeaderTimeout: responseHeaderWait,
		MaxIdleConns:          10,
		IdleConnTimeout:       30 * time.Second,
	}
	if cfg.noKeepAlives {
		// HTTP/1.1 only (see WithoutKeepAlives). A non-nil empty TLSNextProto keeps the transport from negotiating h2 even
		// with ForceAttemptHTTP2 set, so the client offers no ALPN protocol and the server answers HTTP/1.1.
		transport.ForceAttemptHTTP2 = false
		transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	}
	return transport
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
	allow  []Allow
	pinned []Allow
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

// matchesAny reports whether one rule names the host (and the port, when the rule has one).
func matchesAny(rules []Allow, host string, port int) bool {
	for _, rule := range rules {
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
	pinned := matchesAny(g.pinned, host, port)
	excepted := matchesAny(g.allow, host, port)

	addrs, err := g.resolve(ctx, host, pinned, excepted)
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

// resolve returns the addresses to dial. Every address of the name must pass, so a name with one refused address is
// refused whole and the dial can never land on it. A pinned endpoint passes as the caller configured it. Otherwise an
// exception (excepted) lifts only the private-network block: the machine itself stays blocked (see check).
func (g *dialGuard) resolve(ctx context.Context, host string, pinned bool, excepted bool) ([]netip.Addr, error) {
	if literal, err := netip.ParseAddr(host); err == nil {
		return g.checkAll(pinned, excepted, host, []netip.Addr{literal})
	}
	if !pinned && (looksNumeric(host) || isLocalName(host)) {
		return nil, fmt.Errorf("%w: %s", ErrBlockedDestination, host)
	}
	addrs, err := g.lookup(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("resolve %q: no addresses", host)
	}
	return g.checkAll(pinned, excepted, host, addrs)
}

// checkAll applies check to every address of a host, so the first refused address refuses the whole host. The addresses
// are returned as they were resolved, zone included: a pinned link-local endpoint is dialed through its zone.
//
// When the machine's own addresses cannot be read, every destination that is not pinned fails closed: a public address may
// be the machine's own, so nothing is dialed on a guess.
func (g *dialGuard) checkAll(pinned bool, excepted bool, host string, addrs []netip.Addr) ([]netip.Addr, error) {
	out := make([]netip.Addr, 0, len(addrs))
	var local []netip.Addr
	if !pinned {
		var err error
		if local, err = g.ownAddrs(); err != nil {
			return nil, fmt.Errorf("%w: %s: %w", ErrBlockedDestination, host, err)
		}
	}
	for _, addr := range addrs {
		if !pinned {
			if err := check(addr, excepted, local); err != nil {
				return nil, fmt.Errorf("%w: %s resolves to %s", ErrBlockedDestination, host, addr.Unmap().WithZone(""))
			}
		}
		out = append(out, addr.Unmap())
	}
	return out, nil
}

// check decides one address for a connection that is not pinned. Loopback, unspecified, link-local, multicast and the
// machine's own addresses are refused whatever the exception says. Other private and reserved addresses are refused
// unless an exception covers the host. A translated address (NAT64, 6to4) is decided by the IPv4 address it carries, and
// also by the address itself, which may be the machine's own. The zone of an IPv6 address is ignored here: it only names
// the interface to dial through, and comparing with it would let a zoned address slip past the machine's own list.
func check(addr netip.Addr, excepted bool, local []netip.Addr) error {
	compared := addr.Unmap().WithZone("")
	if hardBlocked(compared, local) {
		return ErrBlockedDestination
	}
	if v4, ok := ipv4Compatible(compared); ok && hardBlocked(v4, local) {
		return ErrBlockedDestination
	}
	if v4, ok := embeddedIPv4(compared); ok {
		compared = v4
	}
	if hardBlocked(compared, local) {
		return ErrBlockedDestination
	}
	if !excepted && IsBlocked(compared) {
		return ErrBlockedDestination
	}
	return nil
}

// hardBlocked reports the destinations no exception reaches: the machine itself and the addresses that stand for it or
// for the link (loopback, unspecified, link-local, multicast, and its own interface addresses), and the refused prefixes.
// The address must carry no zone.
func hardBlocked(addr netip.Addr, local []netip.Addr) bool {
	if addr.IsLoopback() || addr.IsUnspecified() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() || addr.IsInterfaceLocalMulticast() || refused(addr) {
		return true
	}
	return slices.Contains(local, addr)
}

// refused reports whether an address lies in a refused prefix.
func refused(addr netip.Addr) bool {
	for _, prefix := range refusedPrefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// ownAddrs returns the machine's addresses. A failure to read them fails closed: no exception can be checked.
func (g *dialGuard) ownAddrs() ([]netip.Addr, error) {
	if g.localAddrs == nil {
		return nil, fmt.Errorf("%w: the machine's addresses are unknown", ErrBlockedDestination)
	}
	addrs, err := g.localAddrs()
	if err != nil {
		return nil, fmt.Errorf("read the machine's addresses: %w", err)
	}
	out := make([]netip.Addr, 0, len(addrs))
	for _, addr := range addrs {
		out = append(out, addr.Unmap().WithZone(""))
	}
	return out, nil
}

// interfaceAddrs reads the addresses of this machine from its interfaces.
func interfaceAddrs() ([]netip.Addr, error) {
	ifaces, err := net.InterfaceAddrs()
	if err != nil {
		return nil, fmt.Errorf("list interface addresses: %w", err)
	}
	out := make([]netip.Addr, 0, len(ifaces))
	for _, iface := range ifaces {
		var ip net.IP
		switch v := iface.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		default:
			continue
		}
		if addr, ok := netip.AddrFromSlice(ip); ok {
			out = append(out, addr.Unmap().WithZone(""))
		}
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
