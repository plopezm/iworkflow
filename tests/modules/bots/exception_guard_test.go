package bots_test

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/netguard"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// The app serves its own routes on the machine's addresses, and the decisions of the user are among them. A bot must not
// reach them through an exception: an exception names a host of the local network, never the machine itself.

// appRoute stands for one of the app's own routes, the decision endpoint of the permissions screen.
const appRoute = "/bots/permissions/requests/x/decision"

// loopbackException is the exception an operator might write for the app itself: its loopback address and port.
func loopbackException(t *testing.T, rawURL string) outbound.FetchException {
	t.Helper()
	u, err := url.Parse(rawURL)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)
	return outbound.FetchException{Host: u.Hostname(), Port: port}
}

func TestHTTPRequestExceptionNeverReachesTheAppItself(t *testing.T) {
	var hits atomic.Int64
	app := webServer(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	exceptions := []outbound.FetchException{loopbackException(t, app.URL)}
	f := newHTTPFixture(t, exceptions)

	_, err := f.call(map[string]any{"method": "POST", "url": app.URL + appRoute, "body": "approve"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "blocked")
	assert.Zero(t, hits.Load(), "the decision route is never reached by the bot")
}

func TestWebFetchExceptionNeverReachesTheAppItself(t *testing.T) {
	var hits atomic.Int64
	app := webServer(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	_, port := hostPortOf(t, app.URL)
	// The name localhost is the same machine as the loopback address: an exception to it is refused too.
	exception := outbound.FetchException{Host: "localhost", Port: port}
	f := newWebFixture(t, exceptionWebConfig(exception))

	_, err := f.call("web_fetch", map[string]any{"url": "http://localhost:" + strconv.Itoa(port) + appRoute})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "blocked")
	assert.Zero(t, hits.Load())
}

// An exception to a name that resolves to one of the machine's own addresses is refused, even though the address is
// private: the machine itself is never an exception.
func TestExceptionToOwnAddressIsRefusedAtDial(t *testing.T) {
	var hits atomic.Int64
	app := webServer(t, func(http.ResponseWriter, *http.Request) { hits.Add(1) })
	own := netguard.WithLocalAddrs(func() ([]netip.Addr, error) { return []netip.Addr{lanAddress}, nil })
	f := newHTTPFixture(t, []outbound.FetchException{webHostPort(t, app.URL)}, own)

	_, err := f.call(map[string]any{"method": "POST", "url": lanURL(app.URL) + appRoute, "body": "approve"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "blocked")
	assert.Zero(t, hits.Load(), "a name that resolves to the machine's own address is never dialed")
}

// DNS can change after the exception was saved. The name first resolves to the private address; when it later resolves
// to loopback, the next connection is refused, and the app is not reached.
func TestExceptionRefusesANameThatNowResolvesToLoopback(t *testing.T) {
	var hits atomic.Int64
	app := webServer(t, func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("ok"))
	})
	var answers atomic.Int64
	lookup := func(_ context.Context, host string) ([]netip.Addr, error) {
		if host != lanHost {
			return nil, fmt.Errorf("unexpected lookup of %s", host)
		}
		if answers.Add(1) == 1 {
			return []netip.Addr{lanAddress}, nil
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	f := newHTTPFixture(t, []outbound.FetchException{webHostPort(t, app.URL)}, netguard.WithLookup(lookup))

	first, err := f.call(map[string]any{"url": lanURL(app.URL) + "/status"})
	require.NoError(t, err)
	assert.Contains(t, first, "ok")
	_, err = f.call(map[string]any{"url": lanURL(app.URL) + "/status"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "blocked")
	assert.Equal(t, int64(1), hits.Load(), "only the first answer, which was private, is dialed")
}

// hostPortOf splits the host and the port of a test server URL.
func hostPortOf(t *testing.T, rawURL string) (string, int) {
	t.Helper()
	u, err := url.Parse(rawURL)
	require.NoError(t, err)
	port, err := strconv.Atoi(u.Port())
	require.NoError(t, err)
	return u.Hostname(), port
}

// exceptionWebConfig is the web configuration with one exception for the bot.
func exceptionWebConfig(exception outbound.FetchException) tools.WebConfig {
	return tools.WebConfig{Exceptions: fakeFetchExceptions{allowed: []outbound.FetchException{exception}}}
}
