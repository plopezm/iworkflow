package components_test

import (
	"bytes"
	"context"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/relay_nodes/presentation/components"
	"iworkflow/internal/modules/relay_nodes/presentation/state"
)

// The rows of the nodes refresh on their own: the list element must morph its content instead of replacing it, so an
// open menu, the focus and a click in progress survive the refresh.
func TestNodesListPollsAndMorphsItsRows(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, components.NodesCard(state.CardView{}).Render(context.Background(), &buf))

	tag := regexp.MustCompile(`<div id="relay-nodes-list"[^>]*>`).FindString(buf.String())
	require.NotEmpty(t, tag, "the card must contain the polling list")
	assert.Contains(t, tag, `hx-get="/relay/nodes/list"`)
	assert.Contains(t, tag, `hx-trigger="load, every 5s"`)
	assert.Contains(t, tag, `hx-swap="morph:innerHTML"`)
	assert.Contains(t, tag, `hx-sync="this:replace"`)
	assert.Contains(t, tag, `hx-disinherit="hx-swap"`)
}

// The master fingerprint is the value each node pins: the card shows it in a read-only field that selects itself on
// focus, so one click and Ctrl+C copy it.
func TestCardShowsTheMasterFingerprintInAReadOnlyFieldThatSelectsOnFocus(t *testing.T) {
	const master string = "aa11bb22cc33dd44ee55ff6600112233445566778899aabbccddeeff00112233"
	var buf bytes.Buffer
	require.NoError(t, components.NodesCard(state.CardView{MasterFingerprint: master}).Render(context.Background(), &buf))

	html := buf.String()
	field := regexp.MustCompile(`<input[^>]*id="relay-master-fingerprint"[^>]*>`).FindString(html)
	require.NotEmpty(t, field, "the card must show the master fingerprint in a field")
	assert.Contains(t, field, `value="`+master+`"`)
	assert.Contains(t, field, "readonly")
	assert.Contains(t, field, `onfocus="this.select()"`)
	assert.Contains(t, html, "Master fingerprint (SHA-256)")
	assert.Contains(t, html, "--master-fingerprint")
}

// Before the identity can be read the card says so, instead of showing an empty field the node cannot pin.
func TestCardSaysTheMasterFingerprintIsUnavailableWhenItIsEmpty(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, components.NodesCard(state.CardView{}).Render(context.Background(), &buf))

	html := buf.String()
	assert.NotContains(t, html, `id="relay-master-fingerprint"`)
	assert.Contains(t, html, `data-relay-master-unavailable`)
	assert.Contains(t, html, "not available")
}

// The labels follow the language of the request, like the rest of the card.
func TestCardTranslatesTheMasterFingerprintLabelsToSpanish(t *testing.T) {
	const master string = "aa11bb22cc33dd44ee55ff6600112233445566778899aabbccddeeff00112233"
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.Es, Chosen: true})
	var buf bytes.Buffer
	require.NoError(t, components.NodesCard(state.CardView{MasterFingerprint: master}).Render(ctx, &buf))

	html := buf.String()
	assert.Contains(t, html, "Huella del maestro (SHA-256)")
	assert.Contains(t, html, "--master-fingerprint")
}
