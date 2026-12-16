package app_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
