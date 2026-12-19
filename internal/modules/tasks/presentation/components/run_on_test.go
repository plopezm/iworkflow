package components_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// renderRunOn renders the run-on field in English, so the texts it asserts are fixed.
func renderRunOn(t *testing.T, node string, nodes []state.NodeChoice) string {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En})
	var buf bytes.Buffer
	require.NoError(t, components.RunOnField("", "", node, nodes).Render(ctx, &buf))
	return buf.String()
}

// The selector is rendered only when a node is enabled. This PC comes first, then the nodes by name.
func TestRunOnFieldIsRenderedOnlyWhenANodeIsEnabled(t *testing.T) {
	t.Parallel()
	nodes := []state.NodeChoice{{ID: "node-ana", Name: "Ana"}, {ID: "node-bob", Name: "Bob"}}

	without := renderRunOn(t, "", nil)
	assert.Empty(t, strings.TrimSpace(without), "no enabled node means no selector at all")

	with := renderRunOn(t, "", nodes)
	require.Contains(t, with, `name="node_id"`)
	thisPC := strings.Index(with, "This PC")
	ana := strings.Index(with, `value="node-ana"`)
	bob := strings.Index(with, `value="node-bob"`)
	require.NotEqual(t, -1, thisPC)
	assert.Less(t, thisPC, ana, "this PC is the first option")
	assert.Less(t, ana, bob, "the nodes follow in the order given")
	assert.Contains(t, with, `value="" selected>This PC`, "an empty node selects this PC")
	assert.Contains(t, with, `>Ana</option>`)
	assert.NotContains(t, with, `value="node-ana" selected`)
}

// The node a task already names is the selected option.
func TestRunOnFieldSelectsTheStoredNode(t *testing.T) {
	t.Parallel()
	html := renderRunOn(t, "node-bob", []state.NodeChoice{{ID: "node-ana", Name: "Ana"}, {ID: "node-bob", Name: "Bob"}})

	assert.Contains(t, html, `value="node-bob" selected>Bob</option>`)
	assert.NotContains(t, html, `value="" selected>This PC`)
}

// A node the task names that is no longer enabled stays listed, marked unavailable, so the selector never shows this PC
// for a task that names another node.
func TestRunOnFieldListsAStoredNodeThatIsNoLongerEnabled(t *testing.T) {
	t.Parallel()
	html := renderRunOn(t, "node-old", []state.NodeChoice{{ID: "node-ana", Name: "Ana"}, {ID: "node-old", Name: "node-old", Unavailable: true}})

	assert.Contains(t, html, `value="node-old" selected>node-old (not available)</option>`)
	assert.NotContains(t, html, `value="" selected>This PC`)
}

// Without a selector the stored node stays in a hidden field, so a save never moves the task to this PC by accident.
func TestRunOnFieldKeepsTheStoredNodeInAHiddenFieldWithoutASelector(t *testing.T) {
	t.Parallel()
	html := renderRunOn(t, "node-ana", nil)

	assert.Contains(t, html, `type="hidden" name="node_id" value="node-ana"`)
	assert.NotContains(t, html, "<select")
}
