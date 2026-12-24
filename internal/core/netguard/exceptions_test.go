package netguard_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/netguard"
)

// ownAddrs are the addresses of this machine in these tests: a LAN interface and a second one.
var ownAddrs = []netip.Addr{netip.MustParseAddr("10.1.2.3"), netip.MustParseAddr("192.168.7.7")}

func withOwnAddrs(addrs ...netip.Addr) netguard.Option {
	return netguard.WithLocalAddrs(func() ([]netip.Addr, error) { return addrs, nil })
}

// dialRecorder replaces the dialer: it records every address the client tries to reach and refuses them all.
type dialRecorder struct {
	mu     sync.Mutex
	dialed []string
}

func (d *dialRecorder) dial(_ context.Context, _ string, address string) (net.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dialed = append(d.dialed, address)
	return nil, errors.New("refused by the test dialer")
}

func (d *dialRecorder) addresses() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.dialed...)
}

// lookupTable answers from a fixed table and fails the test for a name it does not know.
func lookupTable(t *testing.T, table map[string][]string) netguard.LookupFunc {
	t.Helper()
	return func(_ context.Context, host string) ([]netip.Addr, error) {
		answers, ok := table[host]
		if !ok {
			return nil, fmt.Errorf("no such host %q", host)
		}
		out := make([]netip.Addr, 0, len(answers))
		for _, answer := range answers {
			out = append(out, netip.MustParseAddr(answer))
		}
		return out, nil
	}
}

// An exception names a host the bot may reach on a private network. It never reaches the machine itself: loopback,
// the unspecified address, the machine's own addresses and link-local (metadata) addresses stay blocked.
func TestExceptionNeverReachesLoopbackOrUnspecified(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"127.0.0.1", "127.0.0.2", "::1", "::ffff:127.0.0.1", "0.0.0.0", "::", "localhost", "api.localhost"} {
		t.Run(host, func(t *testing.T) {
			t.Parallel()
			rec := &dialRecorder{}
			client := netguard.NewClient(netguard.Policy{Allow: []netguard.Allow{{Host: host}}},
				netguard.WithDialer(rec.dial), netguard.WithLookup(lookupTable(t, nil)))
			_, err := get(t, client, "http://"+net.JoinHostPort(host, "9")+"/")
			require.Error(t, err)
			assert.ErrorIs(t, err, netguard.ErrBlockedDestination, "got %v", err)
			assert.Empty(t, rec.addresses(), "nothing was dialed")
		})
	}
}

// A real local server is the app's own route: an exception to its address must not reach it.
func TestExceptionDoesNotReachTheAppOwnServer(t *testing.T) {
	t.Parallel()
	var hits atomic.Int64
	host, port := serverPort(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	client := netguard.NewClient(netguard.Policy{Allow: []netguard.Allow{{Host: host, Port: port}}})

	_, err := get(t, client, "http://"+net.JoinHostPort(host, strconv.Itoa(port))+"/bots/permissions")
	require.Error(t, err)
	assert.ErrorIs(t, err, netguard.ErrBlockedDestination)
	assert.Zero(t, hits.Load(), "the app's route is never reached through an exception")
}

// A name whose answers include loopback or one of the machine's own addresses is refused whole, exception or not.
func TestExceptionNameResolvingToLocalAddressIsRefused(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		"loopback.example": {"127.0.0.1"},
		"mixed.example":    {"10.0.0.5", "127.0.0.1"},
		"own.example":      {"192.168.7.7"},
		"unspec.example":   {"0.0.0.0"},
		"metadata.example": {"169.254.169.254"},
	}
	for host, answers := range cases {
		t.Run(host, func(t *testing.T) {
			t.Parallel()
			rec := &dialRecorder{}
			client := netguard.NewClient(netguard.Policy{Allow: []netguard.Allow{{Host: host}}},
				netguard.WithDialer(rec.dial), netguard.WithLookup(lookupTable(t, map[string][]string{host: answers})),
				withOwnAddrs(ownAddrs...))
			_, err := get(t, client, "http://"+host+":8080/")
			require.Error(t, err)
			assert.ErrorIs(t, err, netguard.ErrBlockedDestination, "got %v", err)
			assert.Empty(t, rec.addresses())
		})
	}
}

// The machine's own LAN address is blocked even when the exception names it literally.
func TestExceptionNeverReachesOwnInterfaceAddress(t *testing.T) {
	t.Parallel()
	rec := &dialRecorder{}
	client := netguard.NewClient(netguard.Policy{Allow: []netguard.Allow{{Host: "10.1.2.3"}}},
		netguard.WithDialer(rec.dial), withOwnAddrs(ownAddrs...))
	_, err := get(t, client, "http://10.1.2.3:8080/")
	require.Error(t, err)
	assert.ErrorIs(t, err, netguard.ErrBlockedDestination)
	assert.Empty(t, rec.addresses())
}

// Private LAN hosts stay reachable as exceptions, by the name and by the literal address.
func TestExceptionStillReachesPrivateLANHosts(t *testing.T) {
	t.Parallel()
	rec := &dialRecorder{}
	client := netguard.NewClient(netguard.Policy{Allow: []netguard.Allow{{Host: "192.168.1.20", Port: 8080}, {Host: "fileserver.lan"}}},
		netguard.WithDialer(rec.dial), netguard.WithLookup(lookupTable(t, map[string][]string{"fileserver.lan": {"10.0.0.5"}})),
		withOwnAddrs(ownAddrs...))

	_, _ = get(t, client, "http://192.168.1.20:8080/")
	_, _ = get(t, client, "http://fileserver.lan:9000/")
	assert.Equal(t, []string{"192.168.1.20:8080", "10.0.0.5:9000"}, rec.addresses())
}

// DNS can change after an exception was saved. Every connection resolves and checks again, so a name that now answers
// with loopback is refused at dial time, and the address that was checked is the one dialed.
func TestExceptionRechecksDNSAtDialTime(t *testing.T) {
	t.Parallel()
	var answers atomic.Int64
	lookup := func(_ context.Context, _ string) ([]netip.Addr, error) {
		if answers.Add(1) == 1 {
			return []netip.Addr{netip.MustParseAddr("10.0.0.5")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	rec := &dialRecorder{}
	client := netguard.NewClient(netguard.Policy{Allow: []netguard.Allow{{Host: "rebind.example"}}},
		netguard.WithDialer(rec.dial), netguard.WithLookup(lookup), withOwnAddrs(ownAddrs...))

	_, _ = get(t, client, "http://rebind.example:8080/")
	_, err := get(t, client, "http://rebind.example:8080/")
	require.Error(t, err)
	assert.ErrorIs(t, err, netguard.ErrBlockedDestination, "the second answer is refused: %v", err)
	assert.Equal(t, []string{"10.0.0.5:8080"}, rec.addresses(), "only the address checked first is dialed")
}

// Local addresses that cannot be read make every exception fail closed: nothing private is reached on a guess.
func TestExceptionFailsClosedWhenLocalAddressesUnreadable(t *testing.T) {
	t.Parallel()
	rec := &dialRecorder{}
	broken := netguard.WithLocalAddrs(func() ([]netip.Addr, error) { return nil, errors.New("no interface list") })
	client := netguard.NewClient(netguard.Policy{Allow: []netguard.Allow{{Host: "192.168.1.20"}}}, netguard.WithDialer(rec.dial), broken)
	_, err := get(t, client, "http://192.168.1.20:8080/")
	require.Error(t, err)
	assert.Empty(t, rec.addresses())
}

// A pinned endpoint is the one the caller configured (a search service). It may be the loopback address, and only that
// exact host and port.
func TestPinnedEndpointMayBeLoopback(t *testing.T) {
	t.Parallel()
	host, port := serverPort(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	client := netguard.NewClient(netguard.Policy{Pinned: []netguard.Allow{{Host: host, Port: port}}})

	status, err := get(t, client, "http://"+net.JoinHostPort(host, strconv.Itoa(port)))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)
}

// CheckException refuses, on save, the same destinations the dial refuses, so a bad exception is never stored.
func TestCheckExceptionRefusesLocalDestinations(t *testing.T) {
	t.Parallel()
	lookup := netguard.WithLookup(lookupTable(t, map[string][]string{
		"intranet.example": {"127.0.0.1"},
		"fileserver.lan":   {"10.0.0.5"},
		"own.example":      {"192.168.7.7"},
	}))
	blocked := []string{
		"127.0.0.1", "::1", "::ffff:127.0.0.1", "0.0.0.0", "::", "localhost", "LOCALHOST.", "api.localhost",
		"10.1.2.3", "intranet.example", "own.example", "169.254.169.254", "2130706433", "0x7f.1",
	}
	for _, host := range blocked {
		t.Run("blocked "+host, func(t *testing.T) {
			t.Parallel()
			err := netguard.CheckException(context.Background(), host, lookup, withOwnAddrs(ownAddrs...))
			assert.ErrorIs(t, err, netguard.ErrBlockedDestination, "got %v", err)
		})
	}
	for _, host := range []string{"192.168.1.20", "10.0.0.5", "fileserver.lan"} {
		t.Run("allowed "+host, func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, netguard.CheckException(context.Background(), host, lookup, withOwnAddrs(ownAddrs...)))
		})
	}
	t.Run("empty host", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, netguard.CheckException(context.Background(), "  ", lookup, withOwnAddrs(ownAddrs...)))
	})
	t.Run("name that does not resolve is refused, not stored unchecked", func(t *testing.T) {
		t.Parallel()
		assert.Error(t, netguard.CheckException(context.Background(), "nowhere.example", lookup, withOwnAddrs(ownAddrs...)))
	})
}
