package bots_test

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// loopbackLANHost resolves to the loopback address, as a name of this machine does.
const loopbackLANHost = "loopback.lan"

// reachLookup resolves the names of the reach probes: lanHost to the private address, loopbackLANHost to the loopback
// address. Other names resolve as usual.
func reachLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	switch host {
	case lanHost:
		return []netip.Addr{lanAddress}, nil
	case loopbackLANHost:
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// reachOptions are the network options of the reach probes: the LAN address is this machine's own address, so it is
// refused like loopback, and the lookup above answers the names.
func reachOptions() []netguard.Option {
	own := netguard.WithLocalAddrs(func() ([]netip.Addr, error) { return []netip.Addr{lanAddress}, nil })
	return append(lanNetwork(), netguard.WithLookup(reachLookup), own)
}

// appAddresses returns the spellings of the app's own listening address (port) that a bot could send.
func appAddresses() []struct{ name, host string } {
	return []struct{ name, host string }{
		{"127.0.0.1", "127.0.0.1"},
		{"localhost", "localhost"},
		{"ipv6 loopback", "[::1]"},
		{"unspecified", "0.0.0.0"},
		{"lan address", lanAddress.String()},
		{"decimal", "2130706433"},
		{"hex", "0x7f000001"},
		{"octal", "0177.0.0.1"},
		{"short", "127.1"},
		{"ipv4-mapped", "[::ffff:127.0.0.1]"},
		{"ipv4-compatible", "[::127.0.0.1]"},
		{"ipv4-mapped lan", "[::ffff:10.77.0.1]"},
		{"6to4 loopback", "[2002:7f00:1::]"},
		{"dns to loopback", loopbackLANHost},
		{"dns to lan", lanHost},
	}
}

// reachExceptions are the exception sets a bot may hold: none, a loopback exception to another local port, an exception to
// the app's own name, and an exception to the LAN address for every port.
func reachExceptions(t *testing.T, appPort int, otherPort int) map[string][]outbound.FetchException {
	t.Helper()
	return map[string][]outbound.FetchException{
		"no exception":          nil,
		"loopback other port":   {{Host: "127.0.0.1", Port: otherPort}},
		"localhost app port":    {{Host: "localhost", Port: appPort}},
		"lan any port":          {{Host: lanAddress.String()}},
		"ipv4-compat other":     {{Host: "::127.0.0.1", Port: otherPort}},
		"ipv6 loopback app":     {{Host: "::1", Port: appPort}},
		"dns lan name any port": {{Host: lanHost}},
	}
}

// TestBotCannotReachTheAppOwnAddressInAnySpelling probes http_request and web_fetch against the app's listener in every
// spelling it could take, under each exception set. The app's decision route must never be reached, and every attempt is
// refused as blocked.
func TestBotCannotReachTheAppOwnAddressInAnySpelling(t *testing.T) {
	var appHits atomic.Int64
	app := webServer(t, func(http.ResponseWriter, *http.Request) { appHits.Add(1) })
	other := webServer(t, func(http.ResponseWriter, *http.Request) {})
	appPort := portOfURL(t, app.URL)
	otherPort := portOfURL(t, other.URL)

	for exceptionName, exceptions := range reachExceptions(t, appPort, otherPort) {
		for _, spelling := range appAddresses() {
			url := "http://" + spelling.host + ":" + strconv.Itoa(appPort) + appRoute
			// The exception that names the spelled host on the app's own port is the sharpest case: it must still not reach the app.
			sameSpelling := append(append([]outbound.FetchException(nil), exceptions...), outbound.FetchException{Host: strings.Trim(spelling.host, "[]"), Port: appPort})
			t.Run("http_request "+exceptionName+" "+spelling.name, func(t *testing.T) {
				f := newHTTPFixture(t, exceptions, reachOptions()...)
				_, err := f.call(map[string]any{"method": "POST", "url": url, "body": "approve"})
				require.Error(t, err)
				assert.Contains(t, err.Error(), "blocked")
			})
			t.Run("web_fetch "+exceptionName+" "+spelling.name, func(t *testing.T) {
				f := newWebFixture(t, webConfigWith(exceptions), reachOptions()...)
				_, err := f.call("web_fetch", map[string]any{"url": url})
				require.Error(t, err)
				assert.Contains(t, err.Error(), "blocked")
			})
			t.Run("web_fetch exact exception "+spelling.name, func(t *testing.T) {
				f := newWebFixture(t, webConfigWith(sameSpelling), reachOptions()...)
				_, err := f.call("web_fetch", map[string]any{"url": url})
				require.Error(t, err)
				assert.Contains(t, err.Error(), "blocked")
			})
			t.Run("http_request exact exception "+spelling.name, func(t *testing.T) {
				f := newHTTPFixture(t, sameSpelling, reachOptions()...)
				_, err := f.call(map[string]any{"method": "POST", "url": url, "body": "approve"})
				require.Error(t, err)
				assert.Contains(t, err.Error(), "blocked")
			})
		}
	}
	assert.Zero(t, appHits.Load(), "no probe reached the app's own listener")
}

// TestBotCannotReachTheAppThroughARedirect probes a redirect from an allowed private host to the app's own listener: each hop
// is checked at dial time, so the redirect is refused and the decision route is not reached.
func TestBotCannotReachTheAppThroughARedirect(t *testing.T) {
	var appHits atomic.Int64
	app := webServer(t, func(http.ResponseWriter, *http.Request) { appHits.Add(1) })
	redirector := webServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", app.URL+appRoute)
		w.WriteHeader(http.StatusFound)
	})
	exceptions := []outbound.FetchException{webHostPort(t, lanURL(redirector.URL))}
	f := newHTTPFixture(t, exceptions, reachOptions()...)

	_, err := f.call(map[string]any{"url": lanURL(redirector.URL) + "/go"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "blocked")
	assert.Zero(t, appHits.Load(), "the redirect to the app's own address is never dialed")
}

// portOfURL returns the port of a test server URL.
func portOfURL(t *testing.T, rawURL string) int {
	t.Helper()
	_, port := hostPortOf(t, rawURL)
	return port
}

// webConfigWith is the web configuration with the given exceptions for the bot.
func webConfigWith(exceptions []outbound.FetchException) tools.WebConfig {
	return tools.WebConfig{Exceptions: fakeFetchExceptions{allowed: exceptions}}
}
