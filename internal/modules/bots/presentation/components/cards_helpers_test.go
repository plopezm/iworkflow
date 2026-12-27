package components

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// cardOf returns the card that holds marker: from the card's opening tag to its closing tag. A card holds no other section, so
// the first section closed after the marker is its own closing tag, and no section closes between the card's start and the marker.
func cardOf(t *testing.T, html string, marker string) string {
	t.Helper()
	at := strings.Index(html, marker)
	require.GreaterOrEqual(t, at, 0, "no element carries %s", marker)
	start := strings.LastIndex(html[:at], `<section class="sidebar-card`)
	require.GreaterOrEqual(t, start, 0, "%s is not inside a card", marker)
	require.NotContains(t, html[start:at], "</section>", "%s is outside the card that opens before it", marker)
	end := strings.Index(html[at:], "</section>")
	require.GreaterOrEqual(t, end, 0, "the card of %s is not closed", marker)
	return html[start : at+end+len("</section>")]
}
