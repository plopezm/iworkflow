package components

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The complete arguments a request will run with are shown in a collapsible block, open and decided requests alike.
func TestPermissionsShowTheCompleteArgumentsInACollapsibleBlock(t *testing.T) {
	detail := "{\n  \"body\": \"<b>x</b>\\u202e\"\n}"
	target := "integrations:github.create_issue:owner/repo"
	screen := state.PermissionsScreen{
		Open: []state.PermissionRow{{
			ID: "r1", BotName: "Helper", Action: "tool", Target: target, Summary: "Create issue", Detail: detail, CreatedAt: "2026-12-24 10:00",
		}},
		Decided: []state.PermissionRow{{
			ID: "r2", BotName: "Helper", Action: "tool", Target: target, Summary: "Create issue", Detail: detail,
			Decision: "allow_once", DecidedBy: "user", CreatedAt: "2026-12-24 10:00", DecidedAt: "2026-12-24 10:01",
		}},
	}

	html := renderComponent(t, PermissionsBody(screen))

	assert.Equal(t, 2, strings.Count(html, "<details"), "each request has its own collapsible block")
	assert.Equal(t, 2, strings.Count(html, "data-permission-detail"))
	assert.Contains(t, html, "&lt;b&gt;x&lt;/b&gt;", "the arguments are escaped, so they read as text")
	assert.Contains(t, html, `\u202e`, "the escaped character is shown as text")
}

// A request without arguments shows no block.
func TestPermissionsOmitTheArgumentsBlockWhenThereAreNone(t *testing.T) {
	screen := state.PermissionsScreen{
		Open: []state.PermissionRow{{ID: "r3", BotName: "Helper", Action: "http_request", Target: "GET https://x", CreatedAt: "2026-12-24 10:00"}},
	}

	html := renderComponent(t, PermissionsBody(screen))

	assert.NotContains(t, html, "data-permission-detail")
}

// The body the screen refreshes keeps the blocks the reader opened: it is marked the way the other refreshed panels are, so the
// open state of its details survives the morph (see transcript.js keepDetailsOpen).
func TestPermissionsBodyKeepsItsDetailsOpenThroughTheRefresh(t *testing.T) {
	html := renderComponent(t, Permissions(state.PermissionsScreen{}))

	assert.Regexp(t, `<div id="bots-permissions-body"[^>]*data-keep-details`, html)
	assert.Contains(t, html, `hx-swap="morph:innerHTML"`)
}
