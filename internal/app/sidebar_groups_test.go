package app_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// indexAfter returns the offset of marker in body after position from, failing the test when it is
// missing, so a sequence of calls checks the order of the markers.
func indexAfter(t *testing.T, body string, from int, marker string) int {
	t.Helper()
	position := strings.Index(body[from:], marker)
	require.GreaterOrEqual(t, position, 0, "%s is missing or out of order", marker)
	return from + position + len(marker)
}

// The sidebar groups the destinations in closed accordions; the board and the settings stay loose.
func TestSidebarGroupsTheNavigationInClosedAccordions(t *testing.T) {
	rec := get(t, newRouter(t), "/")
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()

	for _, key := range []string{"projects", "documentation", "system"} {
		assert.Equal(t, 1, strings.Count(body, `data-nav-key="`+key+`"`), key)
	}
	assert.Equal(t, 3, strings.Count(body, `aria-expanded="false" data-section-toggle`), "the groups start closed")
	assert.Len(t, regexp.MustCompile(`style="display:\s*none;?" data-section-body`).FindAllString(body, -1), 3, "the group bodies start hidden")

	// Order: board, Projects (workspaces, AGENTS.md), Documentation (Jira, summaries), System (hooks, terminals), settings.
	position := 0
	for _, marker := range []string{
		`href="/"`,
		`data-nav-key="projects"`, `href="/workspaces"`, `href="/agents-files"`,
		`data-nav-key="documentation"`, `href="/jira"`, `href="/summaries"`,
		`data-nav-key="system"`, `href="/hooks"`, `href="/terminals"`,
		`href="/settings"`,
	} {
		position = indexAfter(t, body, position, marker)
	}
}

// The two loose navigation blocks are different landmarks, so each one has its own label.
func TestSidebarLooseNavigationLandmarksHaveDistinctLabels(t *testing.T) {
	rec := get(t, newRouter(t), "/")
	require.Equal(t, http.StatusOK, rec.Code)
	labels := regexp.MustCompile(`<nav [^>]*aria-label="([^"]*)"`).FindAllStringSubmatch(rec.Body.String(), -1)
	seen := map[string]bool{}
	for _, label := range labels {
		assert.False(t, seen[label[1]], "the label %q is used by two navigation landmarks", label[1])
		seen[label[1]] = true
	}
}
