package netguard_test

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/netguard"
)

// A translated address (NAT64 or 6to4) reaches what the IPv4 address it carries reaches, and nothing more. An exception on
// the translated host does not lift a block that the embedded address would meet: the gateway would connect on the
// machine's behalf to its loopback, its own addresses or the local-use NAT64 network.
func TestExceptionNeverReachesTranslatedLocalAddresses(t *testing.T) {
	t.Parallel()
	hosts := []string{
		"64:ff9b::7f00:1",                      // NAT64 of 127.0.0.1
		"2002:7f00:1::1",                       // 6to4 of 127.0.0.1
		"64:ff9b::c0a8:707",                    // NAT64 of 192.168.7.7, this machine
		"2002:c0a8:707::1",                     // 6to4 of 192.168.7.7, this machine
		"64:ff9b:1::808:808",                   // local-use NAT64 prefix: refused outright
		"64:ff9b::a9fe:a9fe",                   // NAT64 of 169.254.169.254 (link-local metadata)
		"2001:0:4136:e378:8000:63bf:3fff:fdd2", // Teredo: the client address is hidden in the address; refused outright
	}
	for _, host := range hosts {
		t.Run(host, func(t *testing.T) {
			t.Parallel()
			rec := &dialRecorder{}
			policy := netguard.Policy{Allow: []netguard.Allow{{Host: host}}}
			client := netguard.NewClient(policy, netguard.WithDialer(rec.dial), withOwnAddrs(ownAddrs...))
			_, err := get(t, client, "http://["+host+"]:8080/")
			require.Error(t, err)
			assert.ErrorIs(t, err, netguard.ErrBlockedDestination, "got %v", err)
			assert.Empty(t, rec.addresses(), "nothing is dialed")
		})
	}
}

// CheckException refuses the same translated forms when they are saved, so a bad exception is never stored.
func TestCheckExceptionRefusesTranslatedLocalAddresses(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"64:ff9b::7f00:1", "2002:7f00:1::1", "64:ff9b::c0a8:707", "2002:c0a8:707::1", "64:ff9b:1::808:808", "2001:0:4136:e378:8000:63bf:3fff:fdd2"} {
		err := netguard.CheckException(context.Background(), host, withOwnAddrs(ownAddrs...))
		assert.ErrorIs(t, err, netguard.ErrBlockedDestination, "%s: %v", host, err)
	}
}

// A translated form of a public address is an ordinary destination: DNS64 networks reach public hosts through it.
func TestTranslatedPublicAddressStillReached(t *testing.T) {
	t.Parallel()
	rec := &dialRecorder{}
	client := netguard.NewClient(netguard.Policy{}, netguard.WithDialer(rec.dial), withOwnAddrs(ownAddrs...))
	_, err := get(t, client, "http://[64:ff9b::808:808]:80/")
	require.Error(t, err)
	assert.False(t, errors.Is(err, netguard.ErrBlockedDestination), "a public translated address is not blocked: %v", err)
	assert.Equal(t, []string{"[64:ff9b::808:808]:80"}, rec.addresses())
	assert.NoError(t, netguard.CheckException(context.Background(), "64:ff9b::808:808", withOwnAddrs(ownAddrs...)))
}

// Unreadable interface addresses fail closed for every destination that is not pinned, public ones included: the check
// cannot tell whether a public address is the machine's own, so nothing is dialed on a guess, with or without an exception.
func TestPublicDestinationFailsClosedWhenLocalAddressesUnreadable(t *testing.T) {
	t.Parallel()
	broken := netguard.WithLocalAddrs(func() ([]netip.Addr, error) { return nil, errors.New("no interface list") })
	lookup := netguard.WithLookup(lookupTable(t, map[string][]string{"public.example": {"1.1.1.1"}}))
	for _, policy := range []netguard.Policy{{}, {Allow: []netguard.Allow{{Host: "public.example"}}}} {
		rec := &dialRecorder{}
		client := netguard.NewClient(policy, netguard.WithDialer(rec.dial), broken, lookup)

		_, err := get(t, client, "http://public.example:80/")
		require.Error(t, err)
		assert.ErrorIs(t, err, netguard.ErrBlockedDestination, "a public host is refused: %v", err)
		assert.Empty(t, rec.addresses(), "nothing is dialed")
	}

	rec := &dialRecorder{}
	client := netguard.NewClient(netguard.Policy{}, netguard.WithDialer(rec.dial), broken)
	_, err := get(t, client, "http://1.1.1.1:80/")
	assert.ErrorIs(t, err, netguard.ErrBlockedDestination, "a public literal is refused too: %v", err)
	assert.Empty(t, rec.addresses())
}

// The machine's own IPv6 address is refused although the IPv4 address it embeds (8.8.8.8 for 2002:808:808:1::77) is public:
// the original address is compared too. Refused with and without an exception, by literal or by name, and never stored.
func TestOwn6to4InterfaceAddressIsRefusedWithAndWithoutException(t *testing.T) {
	t.Parallel()
	own := netip.MustParseAddr("2002:808:808:1::77")
	lookup := netguard.WithLookup(lookupTable(t, map[string][]string{"own6to4.example": {"2002:808:808:1::77"}}))
	for _, host := range []string{"2002:808:808:1::77", "own6to4.example"} {
		for _, policy := range []netguard.Policy{{}, {Allow: []netguard.Allow{{Host: host}}}} {
			rec := &dialRecorder{}
			client := netguard.NewClient(policy, netguard.WithDialer(rec.dial), withOwnAddrs(own), lookup)

			_, err := get(t, client, "http://"+net.JoinHostPort(host, "8080")+"/")
			require.Error(t, err)
			assert.ErrorIs(t, err, netguard.ErrBlockedDestination, "%s with %d exceptions: %v", host, len(policy.Allow), err)
			assert.Empty(t, rec.addresses(), "nothing is dialed")
		}
	}
	assert.ErrorIs(t, netguard.CheckException(context.Background(), "2002:808:808:1::77", lookup, withOwnAddrs(own)), netguard.ErrBlockedDestination)
}

// With the same unreadable interface list, a private destination with no exception still fails closed.
func TestPrivateDestinationFailsClosedWhenLocalAddressesUnreadable(t *testing.T) {
	t.Parallel()
	rec := &dialRecorder{}
	broken := netguard.WithLocalAddrs(func() ([]netip.Addr, error) { return nil, errors.New("no interface list") })
	client := netguard.NewClient(netguard.Policy{}, netguard.WithDialer(rec.dial), broken)

	_, err := get(t, client, "http://192.168.1.20:8080/")
	require.Error(t, err)
	assert.ErrorIs(t, err, netguard.ErrBlockedDestination, "a private host with no exception is refused: %v", err)
	assert.Empty(t, rec.addresses())
}

// A pinned link-local endpoint is dialed through its zone: the zone names the interface, so it is compared without it
// and dialed with it.
func TestPinnedLinkLocalEndpointIsDialedThroughItsZone(t *testing.T) {
	t.Parallel()
	rec := &dialRecorder{}
	policy := netguard.Policy{Pinned: []netguard.Allow{{Host: "fe80::1%eth0", Port: 8080}}}
	transport := netguard.NewTransport(policy, netguard.WithDialer(rec.dial), withOwnAddrs(ownAddrs...))

	_, err := transport.DialContext(context.Background(), "tcp", "[fe80::1%eth0]:8080")
	require.Error(t, err, "the test dialer refuses")
	assert.Equal(t, []string{"[fe80::1%eth0]:8080"}, rec.addresses(), "the dialed address keeps its zone")
}

// A zoned link-local address is refused whatever the zone says: the zone is not part of what the check decides.
func TestZonedLinkLocalAddressIsRefusedWhateverTheZone(t *testing.T) {
	t.Parallel()
	rec := &dialRecorder{}
	transport := netguard.NewTransport(netguard.Policy{Allow: []netguard.Allow{{Host: "fe80::5%eth0"}}}, netguard.WithDialer(rec.dial), withOwnAddrs(ownAddrs...))
	_, err := transport.DialContext(context.Background(), "tcp", "[fe80::5%eth0]:80")
	assert.ErrorIs(t, err, netguard.ErrBlockedDestination)
	assert.Empty(t, rec.addresses())
}
