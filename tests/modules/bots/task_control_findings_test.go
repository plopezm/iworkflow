package bots_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// A start, a create that starts and a correction all say first that they run an agent, then the repository root, and only then the
// names, which are bounded so the statement and the root are never pushed out of view.
func TestAgentStartingSummariesLeadWithTheAgentAndTheRoot(t *testing.T) {
	const root = "Will run an agent in /work/app"
	longTitle := strings.Repeat("t", 150)

	t.Run("start", func(t *testing.T) {
		tasks := &ctlTasks{tasks: []outbound.BotTask{{ID: ctlTaskA, WorkspaceID: ctlWorkspaceA, Title: longTitle, Prompt: "p", Status: "backlog", CanStart: true}}}
		e := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
		_, err := e.call(map[string]any{"action": "start", "task_id": ctlTaskA})
		itgPending(t, err)
		summary := e.approvals.asked[0].Summary
		assert.True(t, strings.HasPrefix(summary, root), "summary starts with the agent and the root: %q", summary)
		assert.NotContains(t, summary, longTitle, "the title is bounded")
		assert.Contains(t, summary, "[cut:")
	})

	t.Run("create and start", func(t *testing.T) {
		e := newTaskEnv(t, ctlTwoWorkspaces(), &ctlTasks{})
		_, err := e.call(map[string]any{"action": "create", "workspace_id": ctlWorkspaceA, "title": "New", "prompt": "do it", "start_now": true})
		itgPending(t, err)
		assert.True(t, strings.HasPrefix(e.approvals.asked[0].Summary, root), "summary starts with the agent and the root")
	})

	t.Run("send", func(t *testing.T) {
		tasks := &ctlTasks{tasks: []outbound.BotTask{{ID: ctlTaskA, WorkspaceID: ctlWorkspaceA, Title: "Fix", Prompt: "p", Status: "running", CanSend: true}}}
		e := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
		_, err := e.call(map[string]any{"action": "send", "task_id": ctlTaskA, "message": "more"})
		itgPending(t, err)
		assert.True(t, strings.HasPrefix(e.approvals.asked[0].Summary, root), "summary starts with the agent and the root")
	})
}

// A start refused for the state of a task shows that state escaped, so an invisible character in it reads as an escape.
func TestTaskStartRefusalShowsItsStatusReadable(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{{ID: ctlTaskA, WorkspaceID: ctlWorkspaceA, Title: "Fix", Status: "running\u200b\nnow", CanStart: false}}}
	e := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	_, err := e.call(map[string]any{"action": "start", "task_id": ctlTaskA})

	require.Error(t, err)
	assert.Contains(t, err.Error(), `running\u200b now`)
	assert.NotContains(t, err.Error(), "\u200b")
	assert.NotContains(t, err.Error(), "\n")
	assert.Empty(t, e.approvals.asked)
}
