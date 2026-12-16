package components_test

import (
	"bytes"
	"context"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
