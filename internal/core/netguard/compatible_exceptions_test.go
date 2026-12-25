package netguard_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/netguard"
)

// An IPv4-compatible address (::/96) is judged by the IPv4 address it carries. An exception on the compatible host never
// reaches the machine itself, its loopback, or a link-local address, whatever the port.
func TestExceptionNeverReachesIPv4CompatibleLocalAddresses(t *testing.T) {
	t.Parallel()
	hosts := []string{
		"::7f00:1",    // ::127.0.0.1, loopback
		"::a9fe:a9fe", // ::169.254.169.254, link-local metadata
		"::c0a8:707",  // ::192.168.7.7, this machine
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

// CheckException refuses the IPv4-compatible forms of the machine and of loopback, so a bad exception is never stored.
func TestCheckExceptionRefusesIPv4CompatibleLocalAddresses(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"::7f00:1", "::a9fe:a9fe", "::c0a8:707"} {
		err := netguard.CheckException(context.Background(), host, withOwnAddrs(ownAddrs...))
		assert.ErrorIs(t, err, netguard.ErrBlockedDestination, "%s: %v", host, err)
	}
}
