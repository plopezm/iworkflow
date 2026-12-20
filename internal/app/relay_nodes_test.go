package app_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/app"
	"iworkflow/internal/core/db/dbtest"
	"iworkflow/internal/core/listen"
	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/restart"
)

// The relay nodes section sits in the Integrations group of the settings screen, and its card is served by the
// composed server. The section content is the placeholder that loads the card.
func TestRelayNodesSectionOpensItsCardOnTheSettingsScreen(t *testing.T) {
	handler := newRouter(t)

	section := get(t, handler, "/dock/pane?path=/settings/relay")
	require.Equal(t, http.StatusOK, section.Code)
	assert.Contains(t, section.Body.String(), "Nodos relay")
	assert.Contains(t, section.Body.String(), `hx-get="/relay/nodes"`)

	card := get(t, handler, "/relay/nodes")
	require.Equal(t, http.StatusOK, card.Code)
	assert.Contains(t, card.Body.String(), `hx-get="/relay/nodes/list"`)
}

// The card shows the fingerprint of the master identity the composed server loaded: the value each node pins.
func TestRelayNodesCardShowsTheMasterFingerprintOfThisPC(t *testing.T) {
	identity, err := relayproto.NewIdentity("iworkflow", time.Now())
	require.NoError(t, err)
	handler := newRouterWithIdentity(t, identity)

	card := get(t, handler, "/relay/nodes")

	require.Equal(t, http.StatusOK, card.Code)
	assert.Contains(t, card.Body.String(), `id="relay-master-fingerprint"`)
	assert.Contains(t, card.Body.String(), `value="`+identity.Fingerprint+`"`)
}

// Without a loaded identity the card says the fingerprint is unavailable, instead of showing an empty field.
func TestRelayNodesCardSaysTheMasterFingerprintIsUnavailableWithoutAnIdentity(t *testing.T) {
	handler := newRouter(t)

	card := get(t, handler, "/relay/nodes")

	require.Equal(t, http.StatusOK, card.Code)
	assert.Contains(t, card.Body.String(), `data-relay-master-unavailable`)
}

// newRouterWithIdentity composes the server like newRouter, with the given master identity loaded.
func newRouterWithIdentity(t *testing.T, identity relayproto.Identity) http.Handler {
	t.Helper()
	static := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(static, "app.css"), []byte("body{}"), 0o600))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := app.New(context.Background(), app.Deps{
		DB:            dbtest.New(t),
		Config:        app.NewTestConfig(t),
		Logger:        logger,
		StaticDir:     static,
		Listen:        listen.Info{Addr: netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), 3000)},
		Restart:       restart.NewHandle(),
		Version:       "9.8.7",
		RelayIdentity: identity,
	})
	require.NoError(t, err)
	return application.Router()
}
