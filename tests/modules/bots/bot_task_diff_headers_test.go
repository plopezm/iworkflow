package bots_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// Text that no readable file header names is never shown. A colour code hides a header from the parser, and the lines after it
// would then read as part of the file before.
func TestTaskDiffNeverShowsTextWithoutAReadableHeader(t *testing.T) {
	coloured := "\x1b[1mdiff --git a/src/hidden.go b/src/hidden.go\x1b[m\n" +
		"\x1b[1m+++ b/src/hidden.go\x1b[m\n" +
		"\x1b[32m+HIDDEN_BODY\x1b[m\n" +
		" plain_context_after_colour\n"
	tasks := &ctlTasks{
		tasks: []outbound.BotTask{runningTask(ctlTaskA, "first")},
		diff: outbound.BotTaskDiff{Patch: "stray text without a header\n" + fileDiff("src/app.go", "package app") +
			coloured + fileDiff("src/other.go", "package other")},
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "diff", "task_id": ctlTaskA})
	require.NoError(t, err)
	assert.Contains(t, out, "package app")
	assert.Contains(t, out, "package other")
	assert.NotContains(t, out, "stray text")
	assert.NotContains(t, out, "HIDDEN_BODY")
	assert.NotContains(t, out, "plain_context_after_colour", "a plain line after an unreadable one is not attributed to the file before")
	assert.NotContains(t, out, "src/hidden.go")
	assert.NotContains(t, out, "\x1b[")
}

// Asking for the file whose header is unreadable gives no contents either.
func TestTaskDiffOfAFileWithUnreadableHeaderShowsNothingOfIt(t *testing.T) {
	tasks := &ctlTasks{
		tasks: []outbound.BotTask{runningTask(ctlTaskA, "first")},
		diff:  outbound.BotTaskDiff{Patch: "\x1b[1mdiff --git a/src/app.go b/src/app.go\x1b[m\n\x1b[32m+SECRET_LINE\x1b[m\n"},
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "diff", "task_id": ctlTaskA})
	require.NoError(t, err)
	assert.NotContains(t, out, "SECRET_LINE")
}

// A quoted header (git quotes a path with a tab) is read: its file is shown, and a protected one is left out by its real path.
func TestTaskDiffReadsQuotedHeadersAndProtectsByTheRealPath(t *testing.T) {
	tasks := &ctlTasks{
		tasks: []outbound.BotTask{runningTask(ctlTaskA, "first")},
		diff: outbound.BotTaskDiff{Patch: "diff --git \"a/notes/tab\\tname.txt\" \"b/notes/tab\\tname.txt\"\n" +
			"--- \"a/notes/tab\\tname.txt\"\n+++ \"b/notes/tab\\tname.txt\"\n@@ -0,0 +1 @@\n+QUOTED_VISIBLE\n" +
			"diff --git \"a/deploy/\\tkey.pem\" \"b/deploy/\\tkey.pem\"\n" +
			"--- \"a/deploy/\\tkey.pem\"\n+++ \"b/deploy/\\tkey.pem\"\n@@ -0,0 +1 @@\n+QUOTED_KEY_MATERIAL\n"},
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "diff", "task_id": ctlTaskA})
	require.NoError(t, err)
	assert.Contains(t, out, "QUOTED_VISIBLE")
	assert.NotContains(t, out, "QUOTED_KEY_MATERIAL")
}

// The app cut the patch, so a file past the cut is not in it. The answer says the diff was cut, not that the task does not change it.
func TestTaskDiffOfAFilePastTheCutSaysTheDiffWasCut(t *testing.T) {
	tasks := &ctlTasks{
		tasks: []outbound.BotTask{runningTask(ctlTaskA, "first")},
		diff: outbound.BotTaskDiff{
			Patch:     fileDiff("src/app.go", "package app"),
			Stat:      " src/app.go | 1 +\n src/later.go | 1 +\n",
			Truncated: true,
		},
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "diff", "task_id": ctlTaskA, "file": "src/later.go"})
	require.NoError(t, err)
	assert.Contains(t, out, "cut")
	assert.NotContains(t, out, "changes no file")
	assert.NotContains(t, out, "does not change")
}
