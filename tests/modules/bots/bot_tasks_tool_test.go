package bots_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// backlogTask is a task waiting to start in workspace A.
func backlogTask(id string, title string) outbound.BotTask {
	return outbound.BotTask{ID: id, WorkspaceID: ctlWorkspaceA, Title: title, Status: "backlog", CanStart: true}
}

// Listing and reading run at once, and the list can be narrowed to one workspace.
func TestTaskListIsFreeAndFiltersByWorkspace(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{
		{ID: ctlTaskA, WorkspaceID: ctlWorkspaceA, Title: "first", Status: "running"},
		{ID: ctlTaskB, WorkspaceID: ctlWorkspaceB, Title: "second", Status: "backlog", CanStart: true},
	}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Contains(t, out, ctlTaskA)
	assert.Contains(t, out, ctlTaskB)

	out, err = env.call(map[string]any{"action": "list", "workspace_id": ctlWorkspaceB})
	require.NoError(t, err)
	assert.NotContains(t, out, ctlTaskA)
	assert.Contains(t, out, ctlTaskB)
	assert.Equal(t, ctlWorkspaceB, tasks.lastFilter)
	assert.Empty(t, env.approvals.asked)
}

// A filter on a workspace that is not registered is an error.
func TestTaskListRefusesAnUnknownWorkspace(t *testing.T) {
	env := newTaskEnv(t, ctlTwoWorkspaces(), &ctlTasks{})

	_, err := env.call(map[string]any{"action": "list", "workspace_id": "99999999-9999-4999-8999-999999999999"})
	require.Error(t, err)
}

// Titles are untrusted: hidden characters are shown as escapes, and the output is marked as external content.
func TestTaskListEscapesHiddenCharactersAndMarksTitlesUntrusted(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{backlogTask(ctlTaskA, "fix\u202egnp.sh and\nnew line")}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.NotContains(t, out, "\u202e", "the raw hidden character never reaches the model")
	assert.Contains(t, out, `fix\u202egnp.sh`)
	assert.Contains(t, out, "<untrusted_web_content")
}

// A read shows the basic state of one task: title, status, workspace and the failure, when there is one.
func TestTaskReadShowsTheBasicState(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{
		{ID: ctlTaskA, WorkspaceID: ctlWorkspaceA, Title: "first", Status: "failed", Error: "agent stopped"},
	}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "read", "task_id": ctlTaskA})
	require.NoError(t, err)
	assert.Contains(t, out, "first")
	assert.Contains(t, out, "failed")
	assert.Contains(t, out, "agent stopped")
	assert.Contains(t, out, ctlWorkspaceA)
	assert.Empty(t, env.approvals.asked)
}

// A failure text of any length does not fill the model's context: the read result is bounded and says so.
func TestTaskReadIsBoundedWhenTheFailureIsLong(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{
		{ID: ctlTaskA, WorkspaceID: ctlWorkspaceA, Title: "first", Status: "failed", Error: strings.Repeat("e", 40<<10)},
	}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "read", "task_id": ctlTaskA})
	require.NoError(t, err)
	assert.Less(t, len(out), 20<<10)
	assert.Contains(t, out, "truncated")
}

// A read of a task that does not exist is an error.
func TestTaskReadRefusesAnUnknownTask(t *testing.T) {
	env := newTaskEnv(t, ctlTwoWorkspaces(), &ctlTasks{})

	_, err := env.call(map[string]any{"action": "read", "task_id": ctlTaskA})
	require.Error(t, err)
}

// Creating a task asks first. After the one-time answer it is created with exactly the approved input, and not started.
// The detail shows the whole prompt, which the summary cuts.
func TestTaskCreateAsksThenCreatesWithExactlyTheApprovedInput(t *testing.T) {
	tasks := &ctlTasks{}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
	args := map[string]any{"action": "create", "workspace_id": ctlWorkspaceA, "title": "Parser", "prompt": ctlLongPrompt}

	_, err := env.call(args)
	id := itgPending(t, err)
	assert.Empty(t, tasks.created, "nothing is created before the user decides")
	require.Len(t, env.approvals.asked, 1)
	call := env.approvals.asked[0]
	assert.Equal(t, "tasks:create:"+ctlWorkspaceA, call.Scope)
	assert.Contains(t, call.Summary, "Parser")
	assert.NotContains(t, call.Summary, "run an agent", "creating alone does not start an agent")
	assert.Contains(t, call.Detail, "THE END OF THE PROMPT")

	env.approvals.allowOnce(t, id)
	out, err := env.call(args)
	require.NoError(t, err)
	require.Len(t, tasks.created, 1)
	assert.Equal(t, outbound.BotNewTask{WorkspaceID: ctlWorkspaceA, Title: "Parser", Prompt: ctlLongPrompt}, tasks.created[0])
	assert.Empty(t, tasks.started)
	assert.Contains(t, out, ctlNewTaskID)
}

// Creating with start-now is one approval, and its summary says it will start and run an agent.
func TestTaskCreateAndStartIsOneApprovalThatSaysItRunsAnAgent(t *testing.T) {
	tasks := &ctlTasks{}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
	args := map[string]any{
		"action": "create", "workspace_id": ctlWorkspaceA, "title": "Parser", "prompt": ctlLongPrompt, "start_now": true,
	}

	_, err := env.call(args)
	id := itgPending(t, err)
	require.Len(t, env.approvals.asked, 1, "one approval for the whole start")
	call := env.approvals.asked[0]
	assert.Equal(t, "tasks:launch:"+ctlWorkspaceA, call.Scope)
	assert.Contains(t, call.Summary, "will start")
	assert.Contains(t, call.Summary, "agent")
	assert.Contains(t, call.Detail, "THE END OF THE PROMPT", "the detail shows the whole prompt")

	env.approvals.allowOnce(t, id)
	_, err = env.call(args)
	require.NoError(t, err)
	require.Len(t, tasks.created, 1)
	assert.True(t, tasks.created[0].StartNow)
	assert.Empty(t, tasks.started, "the start is part of the create, not a second call")
}

// An allow-always answer for creating covers only creating; the create-and-start is a different scope and still asks.
func TestTaskAllowAlwaysOfCreateDoesNotCoverCreateAndStart(t *testing.T) {
	tasks := &ctlTasks{}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
	plain := map[string]any{"action": "create", "workspace_id": ctlWorkspaceA, "prompt": "p"}
	launch := map[string]any{"action": "create", "workspace_id": ctlWorkspaceA, "prompt": "p", "start_now": true}

	_, err := env.call(plain)
	env.approvals.allowAlways(t, itgPending(t, err))
	_, err = env.call(plain)
	require.NoError(t, err)
	require.Len(t, tasks.created, 1)

	_, err = env.call(launch)
	itgPending(t, err)
	assert.Len(t, tasks.created, 1, "the start still waits for the user")
}

// An allow-always answer covers the workspace it was given for, and no other.
func TestTaskAllowAlwaysCoversOnlyThatWorkspace(t *testing.T) {
	tasks := &ctlTasks{}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
	inA := map[string]any{"action": "create", "workspace_id": ctlWorkspaceA, "prompt": "p"}
	inB := map[string]any{"action": "create", "workspace_id": ctlWorkspaceB, "prompt": "p"}

	_, err := env.call(inA)
	env.approvals.allowAlways(t, itgPending(t, err))
	_, err = env.call(inA)
	require.NoError(t, err)

	_, err = env.call(inB)
	itgPending(t, err)
	assert.Len(t, tasks.created, 1)
}

// A start of a task that is not in backlog is refused before asking.
func TestTaskStartRefusesANonBacklogTaskBeforeAsking(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{{ID: ctlTaskA, WorkspaceID: ctlWorkspaceA, Title: "first", Status: "running"}}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	_, err := env.call(map[string]any{"action": "start", "task_id": ctlTaskA})
	require.Error(t, err)
	assert.Empty(t, env.approvals.asked)
	assert.Empty(t, tasks.started)
}

// A start asks first, and after the one-time answer starts exactly that task.
func TestTaskStartAsksThenStartsTheApprovedTask(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{backlogTask(ctlTaskA, "first")}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
	args := map[string]any{"action": "start", "task_id": ctlTaskA}

	_, err := env.call(args)
	id := itgPending(t, err)
	assert.Empty(t, tasks.started)
	require.Len(t, env.approvals.asked, 1)
	call := env.approvals.asked[0]
	// The scope carries a digest of the approved title and prompt, so an allow-always answer stops matching when they change.
	assert.True(t, strings.HasPrefix(call.Scope, "tasks:start:"+ctlTaskA+":"), call.Scope)
	assert.Contains(t, call.Summary, "first")
	assert.Contains(t, call.Summary, "agent")

	env.approvals.allowOnce(t, id)
	out, err := env.call(args)
	require.NoError(t, err)
	assert.Equal(t, []string{ctlTaskA}, tasks.started)
	assert.Contains(t, out, "running")
}

// An allow-always answer for a start covers that task only.
func TestTaskStartAllowAlwaysCoversOnlyThatTask(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{backlogTask(ctlTaskA, "first"), backlogTask(ctlTaskB, "second")}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	_, err := env.call(map[string]any{"action": "start", "task_id": ctlTaskA})
	env.approvals.allowAlways(t, itgPending(t, err))
	_, err = env.call(map[string]any{"action": "start", "task_id": ctlTaskA})
	require.NoError(t, err)

	_, err = env.call(map[string]any{"action": "start", "task_id": ctlTaskB})
	itgPending(t, err)
	assert.Equal(t, []string{ctlTaskA}, tasks.started)
}

// Fields that are not exposed (node, images, agent, limits, priority) and invalid input are refused before asking, and nothing
// is created.
func TestTaskCreateRefusesUnexposedFieldsAndInvalidInputBeforeAsking(t *testing.T) {
	tasks := &ctlTasks{}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
	base := func() map[string]any {
		return map[string]any{"action": "create", "workspace_id": ctlWorkspaceA, "prompt": "p"}
	}
	cases := map[string]map[string]any{
		"node_id":   {"node_id": "n1"},
		"images":    {"images": []string{"x"}},
		"agent":     {"agent": map[string]any{"model": "m"}},
		"limits":    {"limits": map[string]any{"memory_mb": 1}},
		"priority":  {"priority": "high"},
		"empty":     {"prompt": "   "},
		"long":      {"title": strings.Repeat("t", 201)},
		"no-such-w": {"workspace_id": "99999999-9999-4999-8999-999999999999"},
		"relative":  {"workspace_id": "not a uuid"},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			args := base()
			for key, value := range change {
				args[key] = value
			}
			_, err := env.call(args)
			require.Error(t, err)
		})
	}
	assert.Empty(t, env.approvals.asked)
	assert.Empty(t, tasks.created)
}

// The summary shows the title with its hidden characters escaped.
func TestTaskCreateSummaryEscapesHiddenCharactersInTheTitle(t *testing.T) {
	env := newTaskEnv(t, ctlTwoWorkspaces(), &ctlTasks{})

	_, err := env.call(map[string]any{"action": "create", "workspace_id": ctlWorkspaceA, "title": "pay\u202e attention", "prompt": "p"})
	itgPending(t, err)
	summary := env.approvals.asked[0].Summary
	assert.NotContains(t, summary, "\u202e")
	assert.Contains(t, summary, `\u202e`)
}

// A start that fails after the task was created is reported, and the task stays in backlog to be started again.
func TestTaskCreateReportsAStartThatFailedAfterTheTaskWasCreated(t *testing.T) {
	tasks := &ctlTasks{startErr: "the agent could not start"}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
	args := map[string]any{"action": "create", "workspace_id": ctlWorkspaceA, "prompt": "p", "start_now": true}

	_, err := env.call(args)
	env.approvals.allowOnce(t, itgPending(t, err))
	out, err := env.call(args)
	require.NoError(t, err)
	assert.Contains(t, out, "created")
	assert.Contains(t, out, "the agent could not start")
}

// A failed start reaches the model readable: a hidden character, a line break and an escape sequence in the error are shown as
// escapes or spaces, never as the characters themselves.
func TestTaskStartFailureIsShownReadable(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{backlogTask(ctlTaskA, "first")}, startFail: "agent\u200b stopped\nat\x1b[31m boot"}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
	args := map[string]any{"action": "start", "task_id": ctlTaskA}

	_, err := env.call(args)
	env.approvals.allowOnce(t, itgPending(t, err))
	_, err = env.call(args)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "start task: ")
	assert.Contains(t, err.Error(), "agent")
	assert.NotContains(t, err.Error(), "\u200b", "a format character is not shown as itself")
	assert.NotContains(t, err.Error(), "\x1b", "an escape character is not shown as itself")
	assert.NotContains(t, err.Error(), "\n", "a line break does not split the failure")
}

// The list is bounded, and says so.
func TestTaskListIsBoundedAndSaysSo(t *testing.T) {
	tasks := &ctlTasks{}
	for i := 0; i < 400; i++ {
		tasks.tasks = append(tasks.tasks, backlogTask(ctlNewTaskID, strings.Repeat("long title ", 20)))
	}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)

	out, err := env.call(map[string]any{"action": "list"})
	require.NoError(t, err)
	assert.Less(t, len(out), 20<<10)
	assert.Contains(t, out, "truncated")
}

// The tasks tool belongs to its toolset, and its reads are external content.
func TestTaskToolIsOfferedOnlyWithItsToolsetAndItsReadsAreExternal(t *testing.T) {
	env := newTaskEnv(t, ctlTwoWorkspaces(), &ctlTasks{})
	none := ctlBot(t, models.ToolWorkspaces)
	assert.Empty(t, application.NewToolRegistry(env.provider).For(env.ctx, none))

	reader, ok := env.tool.(outbound.ExternalReader)
	require.True(t, ok)
	assert.True(t, reader.ReadsExternal([]byte(`{"action":"list"}`)))
}

// Both toolsets exist, and a new bot has neither: they are enabled one by one in the settings.
func TestWorkspaceAndTaskToolsetsExistAndAreOffByDefault(t *testing.T) {
	assert.Contains(t, models.Toolsets(), models.ToolWorkspaces)
	assert.Contains(t, models.Toolsets(), models.ToolTasks)
	assert.Equal(t, models.Toolset("workspaces"), models.ToolWorkspaces)
	assert.Equal(t, models.Toolset("tasks"), models.ToolTasks)
	bot := ctlBot(t)
	assert.False(t, bot.Has(models.ToolWorkspaces))
	assert.False(t, bot.Has(models.ToolTasks))
}

// An argument that the action does not take is refused before anything is asked or run, and the error names it. A key sent with an
// empty value counts as sent.
func TestTaskActionRefusesAnArgumentOfAnotherActionBeforeRunning(t *testing.T) {
	tasks := &ctlTasks{tasks: []outbound.BotTask{backlogTask(ctlTaskA, "first")}}
	env := newTaskEnv(t, ctlTwoWorkspaces(), tasks)
	cases := []struct {
		name string
		args map[string]any
		arg  string
	}{
		{"start with a new prompt", map[string]any{"action": "start", "task_id": ctlTaskA, "prompt": "new"}, "prompt"},
		{"start with an empty prompt", map[string]any{"action": "start", "task_id": ctlTaskA, "prompt": ""}, "prompt"},
		{"start with a workspace", map[string]any{"action": "start", "task_id": ctlTaskA, "workspace_id": ctlWorkspaceA}, "workspace_id"},
		{"list with a task id", map[string]any{"action": "list", "task_id": ctlTaskA}, "task_id"},
		{"list with start_now false", map[string]any{"action": "list", "start_now": false}, "start_now"},
		{"read with a title", map[string]any{"action": "read", "task_id": ctlTaskA, "title": "x"}, "title"},
		{"create with a task id", map[string]any{"action": "create", "workspace_id": ctlWorkspaceA, "prompt": "p", "task_id": ctlTaskA}, "task_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := env.call(tc.args)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.arg)
		})
	}
	assert.Empty(t, env.approvals.asked)
	assert.Empty(t, tasks.created)
	assert.Empty(t, tasks.started)
}
