package app

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	botsstate "iworkflow/internal/modules/bots/presentation/state"
)

// Every destination names a group the sidebar renders, so a new group cannot be forgotten silently.
func TestEveryNavEntryBelongsToARenderedGroup(t *testing.T) {
	t.Parallel()
	rendered := append([]navGroup{navTop, navBottom}, navAccordions...)
	for _, entry := range navEntries {
		assert.True(t, slices.Contains(rendered, entry.Group), "%s has the group %q, which the sidebar does not render", entry.Href, entry.Group)
	}
	for _, group := range navAccordions {
		assert.NotEmpty(t, navEntriesOf(group), "the accordion %q is empty", group)
		assert.NotEmpty(t, navGroupTitle(t.Context(), group), "the accordion %q has no title", group)
	}
}

// The top and bottom entries sit outside the cards: Tablero is highlighted and Configuración is a dashed button.
func TestSidebarNavigationMarksTopAndBottomEntries(t *testing.T) {
	t.Parallel()
	html := renderHTML(t, navLinks(navEntriesOf(navTop), "Navigation", "sidebar-nav-top"))
	assert.Contains(t, html, "sidebar-nav-top")
	assert.Contains(t, html, `aria-label="Navigation"`)
	html = renderHTML(t, navLinks(navEntriesOf(navBottom), "More", "sidebar-nav-bottom"))
	assert.Contains(t, html, "sidebar-nav-bottom")
}

// Bots sits right under the board in the loose top block; its permissions stay under System.
func TestBotsNavEntryIsListedUnderTheBoard(t *testing.T) {
	t.Parallel()
	top := navEntriesOf(navTop)
	assert.Len(t, top, 2)
	assert.Equal(t, "/", top[0].Href)
	assert.Equal(t, botsstate.BotsPath, top[1].Href)
	system := navEntriesOf(navSystem)
	assert.True(t, slices.ContainsFunc(system, func(entry navEntry) bool { return entry.Href == botsstate.PermissionsPath }))
}
