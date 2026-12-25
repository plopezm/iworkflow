package git

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The app computes its diffs in the node's format: the same flags in the same order. The node's own test pins the same list.
func TestAppDiffArgsUseTheNodesFormat(t *testing.T) {
	assert.Equal(t, []string{
		"-c", "core.quotePath=false", "-c", "diff.suppressBlankEmpty=false", "diff",
		"--no-color", "--no-ext-diff", "--no-textconv", "--find-renames", "--src-prefix=a/", "--dst-prefix=b/", "--submodule=short", "-l0",
		"--stat",
	}, diffArgs("--stat"))
}
