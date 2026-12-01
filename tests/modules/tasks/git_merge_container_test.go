package tasks_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A container merge that is retried merges again the repositories already integrated. Merging a branch that the base
// already contains is a no-op that reports merged: the base does not move, and no conflict is reported.
func TestMergeOfAnAlreadyMergedBranchIsANoOpThatReportsMerged(t *testing.T) {
	f := newWorktreeFixture(t)
	f.commitFile(t, "nuevo.txt", "hola\n", "pi: nuevo")
	first, err := f.adapter.Merge(bg(), f.repo, "main", taskBranch, "Merge tarea")
	require.NoError(t, err)
	require.False(t, first.Conflict)
	// The base moves on after the first merge, as it does when another task is integrated.
	gitCmd(t, f.repo, "commit", "-q", "--allow-empty", "-m", "otro cambio")
	tipBefore := gitCmd(t, f.repo, "rev-parse", "main")

	second, err := f.adapter.Merge(bg(), f.repo, "main", taskBranch, "Merge tarea")

	require.NoError(t, err)
	assert.False(t, second.Conflict)
	assert.Empty(t, second.Files)
	assert.Equal(t, tipBefore, gitCmd(t, f.repo, "rev-parse", "main"), "the base must not move")
	assert.Equal(t, "otro cambio", gitCmd(t, f.repo, "log", "-1", "--format=%s", "main"))
}
