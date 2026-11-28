package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// Port of the Rust tests of src/modules/tasks/presentation/state/diff_report.rs (the pure logic of the printable
// diff report).

func TestSplitPatchPerFileSplitsOnEveryDiffHeader(t *testing.T) {
	t.Parallel()

	patch := "diff --git a/src/a.rs b/src/a.rs\n--- a/src/a.rs\n+++ b/src/a.rs\n@@ -1 +1 @@\n-a\n+b\ndiff --git a/b.txt b/b.txt\n+z"

	files := state.SplitPatchByFile(patch)

	assert.Len(t, files, 2)
	assert.Equal(t, "src/a.rs", files[0].Name)
	assert.Len(t, files[0].Lines, 6)
	assert.Equal(t, []string{"diff --git a/src/a.rs b/src/a.rs", "--- a/src/a.rs", "+++ b/src/a.rs", "@@ -1 +1 @@", "-a", "+b"}, files[0].Lines)
	assert.Equal(t, "b.txt", files[1].Name)
	assert.Equal(t, []string{"diff --git a/b.txt b/b.txt", "+z"}, files[1].Lines)
}

func TestSplitPatchWithoutHeaderIsANamelessChunk(t *testing.T) {
	t.Parallel()

	files := state.SplitPatchByFile("+a\n-b")

	assert.Len(t, files, 1)
	assert.Empty(t, files[0].Name)
	assert.Equal(t, []string{"+a", "-b"}, files[0].Lines)
}

func TestSplitPatchKeepsTheLinesBeforeTheFirstHeader(t *testing.T) {
	t.Parallel()

	files := state.SplitPatchByFile("preamble\ndiff --git a/x b/x\n+1")

	assert.Len(t, files, 2)
	assert.Empty(t, files[0].Name)
	assert.Equal(t, "x", files[1].Name)
}

func TestSplitPatchOfAnEmptyPatchHasNoFiles(t *testing.T) {
	t.Parallel()

	assert.Empty(t, state.SplitPatchByFile(""))
}

func TestSplitPatchFallsBackToTheTextOfAnUnparsableHeader(t *testing.T) {
	t.Parallel()

	files := state.SplitPatchByFile("diff --git weird")

	assert.Len(t, files, 1)
	assert.Equal(t, "weird", files[0].Name)
}

// The report groups each file into its header and its hunks; a hunk is numbered by the position of its @@ line in the
// file, the same number the explanation uses to name it.
func TestSplitReportFilesGroupsEachHunkUnderItsFile(t *testing.T) {
	t.Parallel()

	patch := "diff --git a/src/a.rs b/src/a.rs\n--- a/src/a.rs\n+++ b/src/a.rs\n@@ -1 +1 @@\n-a\n+b\n@@ -9 +9 @@\n-c\n+d\ndiff --git a/b.txt b/b.txt\n@@ -0,0 +1 @@\n+z"

	files := state.SplitReportFiles(patch)

	assert.Len(t, files, 2)
	assert.Equal(t, "src/a.rs", files[0].Name)
	assert.Equal(t, []string{"diff --git a/src/a.rs b/src/a.rs", "--- a/src/a.rs", "+++ b/src/a.rs"}, files[0].Header)
	assert.Len(t, files[0].Hunks, 2)
	assert.Equal(t, 1, files[0].Hunks[0].Number)
	assert.Equal(t, []string{"@@ -1 +1 @@", "-a", "+b"}, files[0].Hunks[0].Lines)
	assert.Equal(t, 2, files[0].Hunks[1].Number)
	assert.Equal(t, []string{"@@ -9 +9 @@", "-c", "+d"}, files[0].Hunks[1].Lines)
	assert.Equal(t, "b.txt", files[1].Name)
	assert.Equal(t, []string{"diff --git a/b.txt b/b.txt"}, files[1].Header)
	assert.Equal(t, 1, files[1].Hunks[0].Number)
}

func TestSplitReportFilesOfAnEmptyPatchHasNoFiles(t *testing.T) {
	t.Parallel()

	assert.Empty(t, state.SplitReportFiles(""))
}
