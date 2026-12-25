package application

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The text of a diff keeps its tabs: tab-indented code stays readable, while the other hidden characters are shown as escapes.
func TestReadableDiffTextKeepsTheTabsOfIndentedCode(t *testing.T) {
	code := "+\tif ok {\n+\t\treturn \"café\"\n+\t}\n"

	assert.Equal(t, code, readableDiffText(code))
	assert.Equal(t, `a\u0007b`, readableDiffText("a\x07b"), "a bell is still shown as an escape")
}

// A path that git quotes as a whole, with its a/ or b/ prefix inside the quotes, is read as the name it stands for.
func TestQuotedNonASCIIPathIsReadAsTheName(t *testing.T) {
	patch := "diff --git \"a/caf\\303\\251.go\" \"b/caf\\303\\251.go\"\n--- \"a/caf\\303\\251.go\"\n+++ \"b/caf\\303\\251.go\"\n@@ -1 +1 @@\n-a\n+b\n"

	files := splitDiff(patch, func(string) bool { return false })

	require.Len(t, files, 1)
	assert.Equal(t, "café.go", files[0].Name)
}

// A long repository root keeps its tail in a summary: the end of a path is where the repository's own name is.
func TestBoundedPathKeepsTheTailOfALongRoot(t *testing.T) {
	root := "/home/someone/" + strings.Repeat("deeply/nested/", 12) + "my-repo"

	shown := boundedPath(root, maxSummaryPathRunes)

	assert.LessOrEqual(t, len([]rune(shown)), maxSummaryPathRunes)
	assert.True(t, strings.HasSuffix(shown, "/my-repo"), "the repository name stays: %s", shown)
	assert.True(t, strings.HasPrefix(shown, "..."), "what was left out is said")
	assert.Equal(t, "/short/root", boundedPath("/short/root", maxSummaryPathRunes), "a root within the limit is unchanged")
}
