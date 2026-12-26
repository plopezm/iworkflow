package components

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/bots/presentation/state"
)

// The permissions tab (S8) is three cards: the requests waiting for the user, the allowances in force, and the requests decided.
// Each card keeps the hook the poll refreshes it by.

func TestPermissionsAreThreeCards(t *testing.T) {
	html := renderES(t, PermissionsBody(state.PermissionsScreen{}))

	cases := []struct{ hook, title string }{
		{"data-permissions-open", ">Pendientes<"},
		{"data-permissions-grants", ">Concedidos<"},
		{"data-permissions-decided", ">Decididos<"},
	}
	for _, c := range cases {
		card := cardOf(t, html, c.hook)
		assert.Contains(t, card, `class="sidebar-card-head`, "%s is a card with its head", c.hook)
		assert.Contains(t, card, c.title, "%s is titled %s", c.hook, c.title)
	}
}

func TestPermissionsRequestRowsStayInTheirCard(t *testing.T) {
	view := state.PermissionsScreen{Open: []state.PermissionRow{{ID: "req-1", BotName: "Atlas", Action: "exec", Target: "go test", AlwaysOffered: true}}}
	html := renderES(t, PermissionsBody(view))
	card := cardOf(t, html, `data-permission-request="req-1"`)

	assert.Contains(t, card, ">Pendientes<", "a waiting request is in the Pendientes card")
	assert.Contains(t, card, `id="permission-allow-once-req-1"`, "the answer buttons keep their ids")
}
