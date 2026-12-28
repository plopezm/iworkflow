package components_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/agent_settings/presentation/components"
)

// The sign-in slot of the agent card is a morph target: its marker keeps the body when the card is re-rendered empty, its
// refresh event asks for a fresh state, and it polls with the bot providers' filter and sync.
func TestSubscriptionSessionSlotCarriesTheMorphMarkerAndRefreshEvent(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, components.SubscriptionSessionSlot("claude").Render(context.Background(), &buf))
	html := buf.String()
	assert.Contains(t, html, `data-agent-session-slot`)
	assert.Contains(t, html, `hx-trigger="load, iwf-session-refresh, every 2s [iwfSessionPollAllowed(this)]"`)
	assert.Contains(t, html, `hx-swap="morph:innerHTML"`)
	assert.Contains(t, html, `hx-sync="this:replace"`)
}

// The agent card loads the module that keeps the sign-in slots through a morph.
func TestRuntimeCardLoadsTheSlotHookModule(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, components.RuntimeCard(components.RuntimeCardProps{Loaded: true, Title: "Agent"}).Render(context.Background(), &buf))
	assert.Contains(t, buf.String(), `<script type="module" src="/static/js/agent_session_slot.js"></script>`)
}
