package netguard_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/netguard"
)

func TestIsBlockedClassifiesAddresses(t *testing.T) {
	t.Parallel()
	cases := []struct {
		addr    string
		blocked bool
	}{
		{"127.0.0.1", true},
		{"127.255.0.9", true},
		{"::1", true},
		{"0.0.0.0", true},
		{"::", true},
		{"10.0.0.1", true},
		{"172.16.0.1", true},
		{"172.31.255.255", true},
		{"192.168.1.1", true},
		{"169.254.169.254", true},
		{"fe80::1", true},
		{"fc00::1", true},
		{"fd12:3456::1", true},
		{"100.64.0.1", true},
		{"192.0.0.8", true},
		{"198.18.0.1", true},
		{"224.0.0.1", true},
		{"255.255.255.255", true},
		{"ff02::1", true},
		{"::ffff:127.0.0.1", true},
		{"::ffff:10.0.0.1", true},
		{"::ffff:169.254.169.254", true},
		{"64:ff9b::7f00:1", true},
		{"2002:7f00:1::1", true},
		{"::7f00:1", true},
		{"::a00:1", true},
		{"::ffff:0:7f00:1", true},
		{"::ffff:0:a00:1", true},
		{"::2", true},
		{"5f00::1", true},
		{"2001:10::1", true},
		{"3fff::1", true},
		{"192.88.99.1", true},
		{"fe80::1%eth0", true},
		{"8.8.8.8", false},
		{"64:ff9b::808:808", false},
		{"2002:808:808::", false},
		{"64:ff9b:1::808:808", true},
		{"64:ff9b::c0a8:707", true},
		{"1.1.1.1", false},
		{"172.32.0.1", false},
		{"2606:4700:4700::1111", false},
		{"::ffff:8.8.8.8", false},
	}
	for _, tc := range cases {
		t.Run(tc.addr, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.blocked, netguard.IsBlocked(netip.MustParseAddr(tc.addr)))
		})
	}
}

// serverPort starts a loopback server and returns its port.
func serverPort(t *testing.T, handler http.Handler) (string, int) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)
	return u.Hostname(), port
}

// get returns the status code; the body is always closed here.
func get(t *testing.T, client *http.Client, target string) (int, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	require.NoError(t, resp.Body.Close())
	return resp.StatusCode, nil
}

func TestClientBlocksLoopbackByDefault(t *testing.T) {
	t.Parallel()
	host, port := serverPort(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("secret")) }))
	client := netguard.NewClient(netguard.Policy{})

	_, err := get(t, client, "http://"+net.JoinHostPort(host, strconv.Itoa(port)))
	require.Error(t, err)
	assert.True(t, errors.Is(err, netguard.ErrBlockedDestination), "got %v", err)
}

func TestClientBlocksLocalhostNameAndTrailingDot(t *testing.T) {
	t.Parallel()
	_, port := serverPort(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	client := netguard.NewClient(netguard.Policy{})
	for _, host := range []string{"localhost", "localhost.", "LOCALHOST", "2130706433", "0x7f.1", "0177.0.0.1", "[::ffff:127.0.0.1]"} {
		_, err := get(t, client, "http://"+host+":"+strconv.Itoa(port))
		require.Error(t, err, host)
		assert.True(t, errors.Is(err, netguard.ErrBlockedDestination), "%s: %v", host, err)
	}
}

func TestClientAllowsExactHostAndPort(t *testing.T) {
	t.Parallel()
	host, port := serverPort(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	client := netguard.NewClient(netguard.Policy{Pinned: []netguard.Allow{{Host: host, Port: port}}})

	status, err := get(t, client, "http://"+net.JoinHostPort(host, strconv.Itoa(port)))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)
}

func TestClientAllowRuleDoesNotCoverOtherPortOrHost(t *testing.T) {
	t.Parallel()
	host, port := serverPort(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	_, otherPort := serverPort(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	client := netguard.NewClient(netguard.Policy{Pinned: []netguard.Allow{{Host: host, Port: port}}})

	_, err := get(t, client, "http://"+net.JoinHostPort(host, strconv.Itoa(otherPort)))
	require.Error(t, err)
	assert.True(t, errors.Is(err, netguard.ErrBlockedDestination))

	_, err = get(t, client, "http://localhost:"+strconv.Itoa(port))
	require.Error(t, err, "an allow rule for an IP must not open the name that resolves to it")
	assert.True(t, errors.Is(err, netguard.ErrBlockedDestination))
}

func TestClientRevalidatesRedirects(t *testing.T) {
	t.Parallel()
	_, forbiddenPort := serverPort(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("internal")) }))
	host, port := serverPort(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, _, _ := net.SplitHostPort(r.Host)
		http.Redirect(w, r, "http://"+net.JoinHostPort(h, strconv.Itoa(forbiddenPort)), http.StatusFound)
	}))
	client := netguard.NewClient(netguard.Policy{Pinned: []netguard.Allow{{Host: host, Port: port}}})

	_, err := get(t, client, "http://"+net.JoinHostPort(host, strconv.Itoa(port)))
	require.Error(t, err)
	assert.True(t, errors.Is(err, netguard.ErrBlockedDestination), "got %v", err)
}

func TestClientStopsAfterTooManyRedirects(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	host, port := serverPort(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, r.URL.Path+"x", http.StatusFound)
	}))
	client := netguard.NewClient(netguard.Policy{Pinned: []netguard.Allow{{Host: host, Port: port}}})

	_, err := get(t, client, "http://"+net.JoinHostPort(host, strconv.Itoa(port))+"/")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "redirects")
	assert.EqualValues(t, 5, hits.Load(), "the sixth hop is never requested")
}

func TestAllowRuleWithoutPortCoversAnyPortOfThatHost(t *testing.T) {
	t.Parallel()
	host, port := serverPort(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	client := netguard.NewClient(netguard.Policy{Pinned: []netguard.Allow{{Host: host}}})

	status, err := get(t, client, "http://"+net.JoinHostPort(host, strconv.Itoa(port)))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)
}

func TestAllowedNameMayResolveToPrivateAddressButOnlyThatName(t *testing.T) {
	t.Parallel()
	lookup := func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("10.0.0.5")}, nil
	}
	var dialed []string
	dial := func(_ context.Context, _, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		return nil, errors.New("stop here")
	}
	client := netguard.NewClient(netguard.Policy{Allow: []netguard.Allow{{Host: " Intranet.Example. ", Port: 8080}}},
		netguard.WithLookup(lookup), netguard.WithDialer(dial))

	_, _ = get(t, client, "http://INTRANET.example:8080/")
	assert.Equal(t, []string{"10.0.0.5:8080"}, dialed, "the rule is case and trailing-dot insensitive")

	_, err := get(t, client, "http://other.example:8080/")
	assert.True(t, errors.Is(err, netguard.ErrBlockedDestination))
	assert.Len(t, dialed, 1)
}

func TestLookupFailureAndEmptyAnswerAreRefused(t *testing.T) {
	t.Parallel()
	dial := func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("must not dial") }
	failing := netguard.NewClient(netguard.Policy{}, netguard.WithDialer(dial),
		netguard.WithLookup(func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }))
	_, err := get(t, failing, "http://gone.example/")
	require.Error(t, err)

	empty := netguard.NewClient(netguard.Policy{}, netguard.WithDialer(dial),
		netguard.WithLookup(func(context.Context, string) ([]netip.Addr, error) { return nil, nil }))
	_, err = get(t, empty, "http://empty.example/")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no addresses")
}

func TestRedirectToOtherSchemeIsRefused(t *testing.T) {
	t.Parallel()
	host, port := serverPort(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
	}))
	client := netguard.NewClient(netguard.Policy{Pinned: []netguard.Allow{{Host: host, Port: port}}})

	_, err := get(t, client, "http://"+net.JoinHostPort(host, strconv.Itoa(port)))
	require.Error(t, err)
	assert.True(t, errors.Is(err, netguard.ErrScheme), "got %v", err)
}

func TestClientRejectsOtherSchemes(t *testing.T) {
	t.Parallel()
	client := netguard.NewClient(netguard.Policy{})
	for _, target := range []string{"file:///etc/passwd", "ftp://example.com/x", "gopher://example.com/", "data:text/plain,hi"} {
		_, err := get(t, client, target)
		require.Error(t, err, target)
		assert.True(t, errors.Is(err, netguard.ErrScheme), "%s: %v", target, err)
	}
}

func TestClientIgnoresProxyEnvironment(t *testing.T) {
	tr := netguard.NewTransport(netguard.Policy{})
	assert.Nil(t, tr.Proxy, "a proxy would connect on behalf of the client and skip the address check")
}

func TestResolvedAddressesAreAllChecked(t *testing.T) {
	t.Parallel()
	lookup := func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("10.0.0.5")}, nil
	}
	dialed := false
	client := netguard.NewClient(netguard.Policy{}, netguard.WithLookup(lookup), netguard.WithDialer(func(context.Context, string, string) (net.Conn, error) {
		dialed = true
		return nil, errors.New("must not dial")
	}))

	_, err := get(t, client, "http://rebind.example/")
	require.Error(t, err)
	assert.True(t, errors.Is(err, netguard.ErrBlockedDestination))
	assert.False(t, dialed, "a name with any private address is refused before dialing")
}

func TestDialsTheValidatedAddressNotTheName(t *testing.T) {
	t.Parallel()
	lookups := 0
	lookup := func(context.Context, string) ([]netip.Addr, error) {
		lookups++
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}
	var dialedAddr string
	client := netguard.NewClient(netguard.Policy{}, netguard.WithLookup(lookup), netguard.WithDialer(func(_ context.Context, _, addr string) (net.Conn, error) {
		dialedAddr = addr
		return nil, errors.New("stop here")
	}))

	_, _ = get(t, client, "http://public.example:8080/")
	assert.Equal(t, "8.8.8.8:8080", dialedAddr)
	assert.Equal(t, 1, lookups)
}
