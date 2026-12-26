package bots_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// runningTask is a task whose agent is alive: it takes a message.
func runningTask(id string, title string) outbound.BotTask {
	return outbound.BotTask{ID: id, WorkspaceID: ctlWorkspaceA, Title: title, Status: "running", CanSend: true}
}

// fileDiff is the unified diff of one file that adds body as its only line.
func fileDiff(name string, body string) string {
	return "diff --git a/" + name + " b/" + name + "\n--- a/" + name + "\n+++ b/" + name + "\n@@ -0,0 +1 @@\n+" + body + "\n"
}

// Result reads the state of the task and the last message of its agent, at once.
func TestTaskResultShowsTheStateAndTheLastMessage(t *testing.T) {
	tasks := &ctlTasks{
		tasks: []outbound.BotTask{{
			ID: ctlTaskA, WorkspaceID: ctlWorkspaceA, Title: "first", Status: "failed", Error: "agent stopped",
		}},
		messages: []string{"first answer", "final answer"},
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "result", "task_id": ctlTaskA})
	require.NoError(t, err)
	assert.Contains(t, out, "failed")
	assert.Contains(t, out, "agent stopped")
	assert.Contains(t, out, "final answer")
	assert.Empty(t, env.approvals.asked, "reading a result is free")
}

// A task that has not run has no message: the result says so.
func TestTaskResultOfABacklogTaskSaysThereIsNoMessage(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{backlogTask(ctlTaskA, "first")}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "result", "task_id": ctlTaskA})
	require.NoError(t, err)
	assert.Contains(t, out, "no message")
}

// A long message is paged: each page is bounded, says which page it is, and a page past the last is refused.
func TestTaskResultPagesALongMessageAndSaysSo(t *testing.T) {
	tasks := &ctlTasks{
		tasks:    []outbound.BotTask{runningTask(ctlTaskA, "first")},
		messages: []string{strings.Repeat("a line of the answer\n", 2000)},
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	first, err := env.call(map[string]any{"action": "result", "task_id": ctlTaskA})
	require.NoError(t, err)
	assert.Contains(t, first, "page 1 of")
	assert.Less(t, len(first), 20<<10)

	second, err := env.call(map[string]any{"action": "result", "task_id": ctlTaskA, "page": 2})
	require.NoError(t, err)
	assert.Contains(t, second, "page 2 of")
	assert.NotEqual(t, first, second)

	_, err = env.call(map[string]any{"action": "result", "task_id": ctlTaskA, "page": 99})
	require.Error(t, err)
	_, err = env.call(map[string]any{"action": "result", "task_id": ctlTaskA, "page": 0})
	require.Error(t, err, "pages start at 1")
}

// Messages come from the agent, so hidden characters are shown as escapes and credentials are scrubbed.
func TestTaskResultEscapesHiddenCharactersAndScrubsCredentials(t *testing.T) {
	const token = "ghp_abcdefghijklmnopqrstuvwxyz0123"
	tasks := &ctlTasks{
		tasks:    []outbound.BotTask{runningTask(ctlTaskA, "first")},
		messages: []string{"done \u202e reversed, token " + token},
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "result", "task_id": ctlTaskA})
	require.NoError(t, err)
	assert.NotContains(t, out, "\u202e", "the raw hidden character never reaches the model")
	assert.Contains(t, out, `\u202e`)
	assert.NotContains(t, out, token)
	assert.Contains(t, out, "<untrusted_web_content")
}

// The diff lists the files, and the contents of a protected file (a dotenv file, a key) are left out with a note.
func TestTaskDiffListsFilesAndOmitsProtectedContents(t *testing.T) {
	tasks := &ctlTasks{
		tasks: []outbound.BotTask{runningTask(ctlTaskA, "first")},
		diff: outbound.BotTaskDiff{Patch: fileDiff("src/app.go", "package app") +
			fileDiff("config/.env", "SECRET=hunter2") + fileDiff("deploy/server.pem", "PRIVATE KEY MATERIAL")},
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "diff", "task_id": ctlTaskA})
	require.NoError(t, err)
	assert.Contains(t, out, "src/app.go")
	assert.Contains(t, out, "config/.env")
	assert.Contains(t, out, "deploy/server.pem")
	assert.Contains(t, out, "package app")
	assert.NotContains(t, out, "hunter2")
	assert.NotContains(t, out, "PRIVATE KEY MATERIAL")
	assert.Contains(t, out, "omitted")
	assert.Empty(t, env.approvals.asked)
}

// A diff of one file gives that file only, and a file the task did not change is an error.
func TestTaskDiffOfOneFileGivesThatFileOnly(t *testing.T) {
	tasks := &ctlTasks{
		tasks: []outbound.BotTask{runningTask(ctlTaskA, "first")},
		diff:  outbound.BotTaskDiff{Patch: fileDiff("src/app.go", "package app") + fileDiff("src/other.go", "package other")},
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "diff", "task_id": ctlTaskA, "file": "src/app.go"})
	require.NoError(t, err)
	assert.Contains(t, out, "package app")
	assert.NotContains(t, out, "package other")

	_, err = env.call(map[string]any{"action": "diff", "task_id": ctlTaskA, "file": "src/missing.go"})
	require.Error(t, err)
}

// Asking for the diff of a protected file gives the note and never its contents.
func TestTaskDiffOfAProtectedFileNeverShowsItsContents(t *testing.T) {
	tasks := &ctlTasks{
		tasks: []outbound.BotTask{runningTask(ctlTaskA, "first")},
		diff:  outbound.BotTaskDiff{Patch: fileDiff("config/.env", "SECRET=hunter2")},
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "diff", "task_id": ctlTaskA, "file": "config/.env"})
	require.NoError(t, err)
	assert.NotContains(t, out, "hunter2")
	assert.Contains(t, out, "omitted")
}

// A whole diff is paged, says which page it is, and says when the app cut the patch.
func TestTaskDiffPagesTheWholeDiffAndSaysWhenTheAppCutIt(t *testing.T) {
	tasks := &ctlTasks{
		tasks: []outbound.BotTask{runningTask(ctlTaskA, "first")},
		diff: outbound.BotTaskDiff{
			Patch:     fileDiff("src/big.go", strings.Repeat("x", 40<<10)),
			Truncated: true,
		},
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	first, err := env.call(map[string]any{"action": "diff", "task_id": ctlTaskA})
	require.NoError(t, err)
	assert.Contains(t, first, "page 1 of")
	assert.Contains(t, first, "cut")
	assert.Less(t, len(first), 20<<10)

	_, err = env.call(map[string]any{"action": "diff", "task_id": ctlTaskA, "page": 99})
	require.Error(t, err)
}

// A correction asks first. The detail shows the message exactly as it is sent, and after the one-time answer the agent gets it.
func TestTaskSendAsksThenSendsTheExactMessage(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{runningTask(ctlTaskA, "first")}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
	args := map[string]any{"action": "send", "task_id": ctlTaskA, "message": "  Please add the missing test.  "}

	_, err := env.call(args)
	id := itgPending(t, err)
	assert.Empty(t, tasks.sent, "nothing is sent before the user decides")
	require.Len(t, env.approvals.asked, 1)
	call := env.approvals.asked[0]
	assert.Equal(t, "tasks:send:"+ctlTaskA, call.Scope)
	assert.Contains(t, call.Detail, "Please add the missing test.")

	env.approvals.allowOnce(t, id)
	out, err := env.call(args)
	require.NoError(t, err)
	assert.Equal(t, []ctlSent{{id: ctlTaskA, message: "Please add the missing test."}}, tasks.sent)
	assert.Contains(t, out, ctlTaskA)
}

// A message reaches only a task that takes one, and that is refused before asking.
func TestTaskSendRefusesATaskThatTakesNoMessageBeforeAsking(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{backlogTask(ctlTaskA, "first")}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	_, err := env.call(map[string]any{"action": "send", "task_id": ctlTaskA, "message": "fix it"})
	require.Error(t, err)
	assert.Empty(t, env.approvals.asked)
	assert.Empty(t, tasks.sent)
}

// An empty message, or one too long to show whole, is refused before asking: it is never cut.
func TestTaskSendRefusesAnEmptyOrOverlongMessageBeforeAsking(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{runningTask(ctlTaskA, "first")}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	_, err := env.call(map[string]any{"action": "send", "task_id": ctlTaskA, "message": "   "})
	require.Error(t, err)
	_, err = env.call(map[string]any{"action": "send", "task_id": ctlTaskA, "message": strings.Repeat("x", 4001)})
	require.Error(t, err)
	assert.Empty(t, env.approvals.asked)
	assert.Empty(t, tasks.sent)
}

// An allow-always answer for a correction covers that task only.
func TestTaskSendAllowAlwaysCoversOnlyThatTask(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{runningTask(ctlTaskA, "first"), runningTask(ctlTaskB, "second")}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	_, err := env.call(map[string]any{"action": "send", "task_id": ctlTaskA, "message": "one"})
	env.approvals.allowAlways(t, itgPending(t, err))
	_, err = env.call(map[string]any{"action": "send", "task_id": ctlTaskA, "message": "two"})
	require.NoError(t, err)

	_, err = env.call(map[string]any{"action": "send", "task_id": ctlTaskB, "message": "three"})
	itgPending(t, err)
	assert.Equal(t, []ctlSent{{id: ctlTaskA, message: "two"}}, tasks.sent)
}

// The start approval shows the prompt the agent will receive.
func TestTaskStartApprovalShowsThePromptTheAgentWillReceive(t *testing.T) {
	task := backlogTask(ctlTaskA, "first")
	task.Prompt = "Write the parser tests. THE PROMPT END."
	tasks := &ctlTasks{tasks: []outbound.BotTask{task}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	_, err := env.call(map[string]any{"action": "start", "task_id": ctlTaskA})
	itgPending(t, err)
	require.Len(t, env.approvals.asked, 1)
	assert.Contains(t, env.approvals.asked[0].Detail, "THE PROMPT END.")
}

// A start approved for one prompt does not match once the stored prompt changed: neither a one-time answer nor an allow-always
// one covers the new prompt.
func TestTaskStartApprovalNoLongerMatchesWhenThePromptChanged(t *testing.T) {
	task := backlogTask(ctlTaskA, "first")
	task.Prompt = "Write the parser tests."
	args := map[string]any{"action": "start", "task_id": ctlTaskA}

	t.Run("one-time answer", func(t *testing.T) {
		tasks := &ctlTasks{tasks: []outbound.BotTask{task}}
		env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
		_, err := env.call(args)
		env.approvals.allowOnce(t, itgPending(t, err))

		tasks.tasks[0].Prompt = "Delete the parser instead."
		_, err = env.call(args)
		itgPending(t, err)
		assert.Empty(t, tasks.started)
	})

	t.Run("allow always", func(t *testing.T) {
		tasks := &ctlTasks{tasks: []outbound.BotTask{task}}
		env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
		_, err := env.call(args)
		env.approvals.allowAlways(t, itgPending(t, err))
		_, err = env.call(args)
		require.NoError(t, err)

		tasks.tasks[0].Status, tasks.tasks[0].CanStart = "backlog", true
		tasks.tasks[0].Prompt = "Delete the parser instead."
		_, err = env.call(args)
		itgPending(t, err)
		assert.Equal(t, []string{ctlTaskA}, tasks.started, "only the approved start ran")
	})

	t.Run("changed title", func(t *testing.T) {
		tasks := &ctlTasks{tasks: []outbound.BotTask{task}}
		env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
		_, err := env.call(args)
		env.approvals.allowAlways(t, itgPending(t, err))

		tasks.tasks[0].Title = "renamed"
		_, err = env.call(args)
		itgPending(t, err)
		assert.Empty(t, tasks.started)
	})
}

// The new actions refuse an argument that they do not take, before anything is asked or run.
func TestTaskReviewActionsRefuseArgumentsOfAnotherAction(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{runningTask(ctlTaskA, "first")}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
	cases := []struct {
		name string
		args map[string]any
		arg  string
	}{
		{"result with a message", map[string]any{"action": "result", "task_id": ctlTaskA, "message": "x"}, "message"},
		{"result with a file", map[string]any{"action": "result", "task_id": ctlTaskA, "file": "a.go"}, "file"},
		{"diff with a message", map[string]any{"action": "diff", "task_id": ctlTaskA, "message": "x"}, "message"},
		{"send with a file", map[string]any{"action": "send", "task_id": ctlTaskA, "message": "x", "file": "a.go"}, "file"},
		{"send with a page", map[string]any{"action": "send", "task_id": ctlTaskA, "message": "x", "page": 1}, "page"},
		{"read with a page", map[string]any{"action": "read", "task_id": ctlTaskA, "page": 1}, "page"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := env.call(tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.arg)
		})
	}
	assert.Empty(t, env.approvals.asked)
	assert.Empty(t, tasks.sent)
}

// The description says the tool reviews with the result and the diff and asks for changes with send, and never merges.
func TestTaskToolDescriptionSaysHowToReview(t *testing.T) {
	env := newTaskEnv(t, ctlTwoWorkspaces(), &ctlTasks{})
	description := env.tool.Description()
	assert.Contains(t, description, "result")
	assert.Contains(t, description, "diff")
	assert.Contains(t, description, "send")
	assert.Contains(t, description, "does not merge")
}
