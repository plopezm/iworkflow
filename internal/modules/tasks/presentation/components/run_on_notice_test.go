package components_test

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// renderNoticeIn renders a component in English, so the texts the tests assert are fixed.
func renderNoticeIn(t *testing.T, component templ.Component) string {
	t.Helper()
	ctx := i18n.WithState(context.Background(), i18n.State{Locale: i18n.En})
	var buf bytes.Buffer
	require.NoError(t, component.Render(ctx, &buf))
	return buf.String()
}

// triggerOf returns the hx-trigger of the notice element.
func triggerOf(t *testing.T, html string) string {
	t.Helper()
	match := regexp.MustCompile(`hx-trigger="([^"]*)"`).FindStringSubmatch(html)
	require.NotNil(t, match, "the notice has an hx-trigger")
	return match[1]
}

// Only a node that runs the task gets notices. With a node and a dirty local repository the warning shows too; the
// no-push notice is always there with a node. This PC gets nothing.
func TestRunOnNoticeShowsOnlyWhatTheChosenNodeMeans(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name        string
		remote      bool
		dirty       bool
		wantWarning bool
		wantNoPush  bool
	}{
		{name: "a node with a dirty repository warns and says it cannot push", remote: true, dirty: true, wantWarning: true, wantNoPush: true},
		{name: "a node with a clean repository only says it cannot push", remote: true, dirty: false, wantNoPush: true},
		{name: "this PC never warns, even with a dirty repository", remote: false, dirty: true},
		{name: "this PC with a clean repository shows nothing", remote: false, dirty: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			html := renderNoticeIn(t, components.RunOnNotice(state.RunOnNotice{Scope: "abc123", Remote: tc.remote, Dirty: tc.dirty}))

			if tc.wantWarning {
				assert.Contains(t, html, "The local repository has uncommitted changes", "the warning names the uncommitted changes")
				assert.Contains(t, html, "notice-warn")
			} else {
				assert.NotContains(t, html, "uncommitted changes")
				assert.NotContains(t, html, "notice-warn")
			}
			if tc.wantNoPush {
				assert.Contains(t, html, "The agent on the node cannot push: the node has no git credentials.")
			} else {
				assert.NotContains(t, html, "cannot push")
			}
		})
	}
}

// A refreshed notice asks again only through its triggers, and it swaps itself with a morph: a load trigger on the
// refreshed element would ask again forever.
func TestRunOnNoticeRefreshesItselfWithAMorphAndNoLoop(t *testing.T) {
	t.Parallel()

	html := renderNoticeIn(t, components.RunOnNotice(state.RunOnNotice{Scope: "abc123", Remote: true}))

	assert.Contains(t, html, `id="board-run-on-notice-abc123"`)
	assert.Contains(t, html, `hx-get="/board/tasks/run-on-notice?scope=abc123"`)
	assert.Contains(t, html, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, html, `hx-sync="this:replace"`)
	trigger := triggerOf(t, html)
	assert.Contains(t, trigger, "change[", "a change of the selectors refreshes the notice")
	assert.Contains(t, trigger, "from:body")
	assert.NotContains(t, trigger, "load", "a refreshed notice does not ask on load")
}

// The first render asks for the state once; that is the only load trigger.
func TestRunOnNoticeAsksOnceWhenItFirstRenders(t *testing.T) {
	t.Parallel()

	html := renderNoticeIn(t, components.RunOnNotice(state.RunOnNotice{Scope: "abc123", Load: true}))

	assert.Contains(t, triggerOf(t, html), "load")
}

// The refresh reads the run-on selector and the workspace select of its own form by id.
func TestRunOnNoticeReadsTheSelectorsOfItsForm(t *testing.T) {
	t.Parallel()

	html := renderNoticeIn(t, components.RunOnNotice(state.RunOnNotice{Scope: "abc123"}))

	assert.Contains(t, html, `hx-include="#board-run-on-abc123, #board-workspace-select-abc123"`)
}

// The edit page has a fixed workspace: the notice carries it in its path, under its own name, so a create page
// refresh never mixes it with the workspace select.
func TestRunOnNoticeCarriesTheFixedWorkspaceOfTheEditPage(t *testing.T) {
	t.Parallel()

	html := renderNoticeIn(t, components.RunOnNotice(state.RunOnNotice{Scope: "abc123", FixedWorkspace: "w1"}))

	assert.Contains(t, html, `hx-get="/board/tasks/run-on-notice?fixed_workspace_id=w1&amp;scope=abc123"`)
}

// With this PC chosen the field asks for nothing on load: the page makes no request it did not make before.
func TestRunOnFieldDoesNotAskOnLoadForThisPC(t *testing.T) {
	t.Parallel()
	nodes := []state.NodeChoice{{ID: "node-ana", Name: "Ana"}}

	html := renderNoticeIn(t, components.RunOnField("abc123", "", "", nodes))

	assert.Contains(t, html, `id="board-run-on-notice-abc123"`)
	assert.NotContains(t, triggerOf(t, html), "load")
	assert.NotContains(t, html, "cannot push")
}

// The run-on selector's container is in the form: the select has its id, and the notice renders with its first load.
func TestRunOnFieldRendersTheNoticeAndItsSelectorIds(t *testing.T) {
	t.Parallel()
	nodes := []state.NodeChoice{{ID: "node-ana", Name: "Ana"}}

	html := renderNoticeIn(t, components.RunOnField("abc123", "", "node-ana", nodes))

	assert.Contains(t, html, `name="node_id" id="board-run-on-abc123"`)
	assert.Contains(t, html, `id="board-run-on-notice-abc123"`)
	assert.Contains(t, triggerOf(t, html), "load", "the first render of the field asks for the state once")
	assert.Contains(t, html, "The agent on the node cannot push", "a stored node shows the no-push notice at once")
	assert.False(t, strings.Contains(html, "uncommitted changes"), "the warning waits for the first check")
}
