package app

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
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
