package bots_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// The bot's page lists its network exceptions and adds or removes one. A private host of the local network is accepted;
// the machine itself, its loopback and the names that resolve to it are refused before anything is stored.
func TestBotPageAddsAPrivateHostAsAnException(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()

	page := env.do(t, http.MethodGet, "/bots/bot/helper/screen", nil)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "No exceptions: the bot reaches no private network.")

	rec := env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/add", url.Values{"host": {"  FileServer.LAN. "}, "port": {"8080"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Exception added.")
	assert.Contains(t, rec.Body.String(), "fileserver.lan:8080", "the canonical host is listed")

	stored, err := env.web.ListFetchExceptions(ctx, "helper")
	require.NoError(t, err)
	assert.Equal(t, []outbound.FetchException{{Host: "fileserver.lan", Port: 8080}}, stored)
}

// The machine itself is never an exception: loopback, the name localhost, and the machine's own address are refused, and
// nothing is stored.
func TestBotPageRefusesTheMachineItself(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	for _, host := range []string{"127.0.0.1", "::1", "0.0.0.0", "localhost", "192.168.7.7", "api.localhost"} {
		rec := env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/add", url.Values{"host": {host}, "port": {"8080"}})
		require.Equal(t, http.StatusOK, rec.Code, host)
		assert.Contains(t, rec.Body.String(), "invalid fetch exception", host)
		assert.NotContains(t, rec.Body.String(), "Exception added.", host)
	}
	stored, err := env.web.ListFetchExceptions(ctx, "helper")
	require.NoError(t, err)
	assert.Empty(t, stored)
}

// A port outside the range, or a value that is not a host, is refused on the screen with the draft kept.
func TestBotPageRefusesMalformedExceptionsAndKeepsTheDraft(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/add", url.Values{"host": {"fileserver.lan"}, "port": {"70000"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "The port must be a number from 0 to 65535.")
	assert.Contains(t, rec.Body.String(), `value="fileserver.lan"`, "the host typed stays in the form")

	rec = env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/add", url.Values{"host": {"http://fileserver.lan/x"}, "port": {""}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "invalid fetch exception")
	stored, err := env.web.ListFetchExceptions(context.Background(), "helper")
	require.NoError(t, err)
	assert.Empty(t, stored)
}

// A name that does not resolve is not stored unchecked: the vetter must see it resolve to a host it may accept.
func TestBotPageRefusesANameThatDoesNotResolve(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/add", url.Values{"host": {"nowhere.example"}, "port": {"0"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "nowhere.example")
	stored, err := env.web.ListFetchExceptions(context.Background(), "helper")
	require.NoError(t, err)
	assert.Empty(t, stored)
}

// Removing an exception takes it off the page and out of the store; port 0 is shown as any port.
func TestBotPageRemovesAnException(t *testing.T) {
	env := screenSetup(t)
	ctx := context.Background()
	require.NoError(t, env.web.AddFetchException(ctx, "helper", outbound.FetchException{Host: "fileserver.lan", Port: 0}))

	page := env.do(t, http.MethodGet, "/bots/bot/helper/screen", nil)
	assert.Contains(t, page.Body.String(), "fileserver.lan (any port)")

	rec := env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/delete", url.Values{"host": {"fileserver.lan"}, "port": {"0"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Exception removed.")
	stored, err := env.web.ListFetchExceptions(ctx, "helper")
	require.NoError(t, err)
	assert.Empty(t, stored)
}

// An exception form from another site never reaches the handler.
func TestCrossSiteExceptionIsRefused(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodPost, "/bots/bot/helper/exceptions/add", url.Values{"host": {"fileserver.lan"}, "port": {"80"}},
		"Origin", "https://attacker.example")
	assert.Equal(t, http.StatusForbidden, rec.Code)
	stored, err := env.web.ListFetchExceptions(context.Background(), "helper")
	require.NoError(t, err)
	assert.Empty(t, stored)
}

// An exception for a bot that does not exist is refused.
func TestExceptionForAnUnknownBotIsRefused(t *testing.T) {
	env := screenSetup(t)
	rec := env.do(t, http.MethodPost, "/bots/bot/ghost/exceptions/add", url.Values{"host": {"fileserver.lan"}, "port": {"80"}})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "bot not found")
}
