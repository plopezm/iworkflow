package irelay

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The node computes its diffs in the app's format: the same flags in the same order, so a diff reads the same on either side. The
// app's own test pins the same list, so a change to one copy alone fails a test.
func TestNodeDiffCommandUsesTheAppsFormat(t *testing.T) {
	assert.Equal(t, []string{
		"-c", "core.quotePath=false", "-c", "diff.suppressBlankEmpty=false", "diff",
		"--no-color", "--no-ext-diff", "--no-textconv", "--find-renames", "--src-prefix=a/", "--dst-prefix=b/", "--submodule=short", "-l0",
		"--stat",
	}, diffCommand("--stat"))
}
