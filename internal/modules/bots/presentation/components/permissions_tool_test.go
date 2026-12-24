package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// A tool request shows what it asks for in words, under the label of its kind; a one-time tool answer says it covers that
// exact call, not headers and a body.
func TestPermissionsShowTheToolSummaryAndLabelTheKind(t *testing.T) {
	screen := state.PermissionsScreen{
		Open: []state.PermissionRow{{
			ID: "r1", BotName: "Helper", Action: "tool", Target: "integrations:github.create_issue:owner/repo",
			Summary: "Create issue in owner/repo: Fix login", CreatedAt: "2026-12-24 10:00",
		}},
		Grants: []state.GrantRow{{
			ID: "g1", BotName: "Helper", Action: "tool", Target: "integrations:github.create_issue:owner/repo",
			OnceScope: "args sha256=abc", Once: true, CreatedAt: "2026-12-24 10:01",
		}},
	}
	html := renderComponent(t, PermissionsBody(screen))

	assert.Contains(t, html, "Create issue in owner/repo: Fix login", "the request shows its summary")
	assert.Contains(t, html, `data-permission-summary`)
	assert.Contains(t, html, "Tool action", "the kind of the request is labelled")
	assert.Contains(t, html, "integrations:github.create_issue:owner/repo")
	assert.Contains(t, html, "Allow once covers only this exact call, with these arguments:", "the one-time scope names the call")
	assert.NotContains(t, html, "headers and this body", "a tool call has no headers or body")
}

// An http request keeps its wording: its one-time answer covers its headers and its body, not an exact call.
func TestHTTPOnceScopeKeepsItsWording(t *testing.T) {
	screen := state.PermissionsScreen{
		Open: []state.PermissionRow{{
			ID: "r2", BotName: "Helper", Action: "http_request", Target: "POST https://api.example.com/items",
			OnceScope: "accept=\"\" content-type=\"\" body=none", CreatedAt: "2026-12-24 10:00",
		}},
	}
	html := renderComponent(t, PermissionsBody(screen))
	assert.Contains(t, html, "Allow once covers only this request, with these headers and this body:")
	assert.Contains(t, html, "http_request", "the http action keeps its name")
	assert.NotContains(t, html, "exact call")
}
