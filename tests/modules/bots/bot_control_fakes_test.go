package bots_test

import (
	"context"
	"errors"
	"iworkflow/internal/core/guard"
	"testing"

	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// Identifiers of the fake workspaces and tasks of the control tests. They are UUIDs, as the app creates them.
const (
	ctlWorkspaceA = "11111111-1111-4111-8111-111111111111"
	ctlWorkspaceB = "22222222-2222-4222-8222-222222222222"
	ctlNewWorkRef = "33333333-3333-4333-8333-333333333333"
	ctlNewTaskID  = "44444444-4444-4444-8444-444444444444"
	ctlTaskA      = "55555555-5555-4555-8555-555555555555"
	ctlTaskB      = "66666666-6666-4666-8666-666666666666"
)

// ctlPolicy is the policy of the control tests: the app data folder and the home folder.
var ctlPolicy = models.WorkspacePolicy{DataDir: "/data/iwf", Home: "/home/u"}

// ctlLongPrompt is longer than the summary shows, so only the detail carries its end.
const ctlLongPrompt string = "Refactor the parser. " + "filler text repeated to pass the summary width " +
	"filler text repeated to pass the summary width THE END OF THE PROMPT"

// ctlRegistration is one registration the fake registry received.
type ctlRegistration struct {
	root string
	name string
}

// ctlWorkspaces is the fake workspace catalog and registry. ResolveRoot maps a folder to its repository root; from call
// movesAfter on, it returns laterRoot instead, so a test can move the root between the ask and the run.
type ctlWorkspaces struct {
	listed       []outbound.WorkspaceRef
	roots        map[string]string
	resolveCalls int
	movesAfter   int
	laterRoot    string
	registered   []ctlRegistration
}

// ctlTwoWorkspaces returns a catalog with two registered workspaces, A and B.
func ctlTwoWorkspaces() *ctlWorkspaces {
	return &ctlWorkspaces{
		listed: []outbound.WorkspaceRef{
			{ID: ctlWorkspaceA, Name: "app", Path: "/work/app"},
			{ID: ctlWorkspaceB, Name: "site", Path: "/work/site"},
		},
		roots: map[string]string{"/work/app": "/work/app", "/work/site": "/work/site"},
	}
}

// ListWorkspaces returns the registered workspaces.
func (w *ctlWorkspaces) ListWorkspaces(context.Context) ([]outbound.WorkspaceRef, error) {
	return append([]outbound.WorkspaceRef(nil), w.listed...), nil
}

// ResolveRoot returns the repository root of a folder, as the fake knows it.
func (w *ctlWorkspaces) ResolveRoot(_ context.Context, path string) (string, error) {
	w.resolveCalls++
	if w.laterRoot != "" && w.resolveCalls > w.movesAfter {
		return w.laterRoot, nil
	}
	root, ok := w.roots[path]
	if !ok {
		return "", errors.New("not inside a git repository")
	}
	return root, nil
}

// Register records the registration and lists the new workspace.
func (w *ctlWorkspaces) Register(_ context.Context, root string, name string) (outbound.WorkspaceRef, error) {
	w.registered = append(w.registered, ctlRegistration{root: root, name: name})
	ref := outbound.WorkspaceRef{ID: ctlNewWorkRef, Name: name, Path: root}
	w.listed = append(w.listed, ref)
	return ref, nil
}

// ctlTasks is the fake task port. It records every call and the new tasks it creates.
type ctlTasks struct {
	tasks      []outbound.BotTask
	lastFilter string
	created    []outbound.BotNewTask
	started    []string
	startErr   string
	// startFail, when set, makes StartTask fail with this text.
	startFail string
	// messages are the messages the agent wrote, oldest first; diff is the diff the app returns; sent records each message sent.
	messages []string
	diff     outbound.BotTaskDiff
	sent     []ctlSent
}

// ctlSent is one message the fake task port received.
type ctlSent struct {
	id      string
	message string
}

// ListTasks returns the tasks of the workspace, or all of them when the filter is blank.
func (c *ctlTasks) ListTasks(_ context.Context, workspaceID string) ([]outbound.BotTask, error) {
	c.lastFilter = workspaceID
	var listed []outbound.BotTask
	for _, task := range c.tasks {
		if workspaceID == "" || task.WorkspaceID == workspaceID {
			listed = append(listed, task)
		}
	}
	return listed, nil
}

// GetTask returns the task with the id.
func (c *ctlTasks) GetTask(_ context.Context, id string) (outbound.BotTask, error) {
	for _, task := range c.tasks {
		if task.ID == id {
			return task, nil
		}
	}
	return outbound.BotTask{}, errors.New("task not found")
}

// CreateTask records the input and stores the new task. With StartNow and no start error it is running.
func (c *ctlTasks) CreateTask(_ context.Context, input outbound.BotNewTask) (outbound.BotCreatedTask, error) {
	c.created = append(c.created, input)
	task := outbound.BotTask{ID: ctlNewTaskID, WorkspaceID: input.WorkspaceID, Title: input.Title, Status: "backlog", CanStart: true}
	if input.StartNow && c.startErr == "" {
		task.Status = "running"
		task.CanStart = false
	}
	c.tasks = append(c.tasks, task)
	return outbound.BotCreatedTask{Task: task, StartError: c.startErr}, nil
}

// StartTask records the start and marks the task running.
func (c *ctlTasks) StartTask(_ context.Context, id string) (outbound.BotTask, error) {
	c.started = append(c.started, id)
	if c.startFail != "" {
		return outbound.BotTask{}, errors.New(c.startFail)
	}
	for i := range c.tasks {
		if c.tasks[i].ID == id {
			c.tasks[i].Status = "running"
			c.tasks[i].CanStart = false
			return c.tasks[i], nil
		}
	}
	return outbound.BotTask{}, errors.New("task not found")
}

// TaskMessages returns the last limit messages of the agent, oldest first.
func (c *ctlTasks) TaskMessages(_ context.Context, _ string, limit int) ([]string, error) {
	if limit >= len(c.messages) {
		return append([]string(nil), c.messages...), nil
	}
	return append([]string(nil), c.messages[len(c.messages)-limit:]...), nil
}

// TaskDiff returns the diff the fake holds.
func (c *ctlTasks) TaskDiff(context.Context, string) (outbound.BotTaskDiff, error) {
	return c.diff, nil
}

// SendMessage records the message.
func (c *ctlTasks) SendMessage(_ context.Context, id string, message string) error {
	c.sent = append(c.sent, ctlSent{id: id, message: message})
	return nil
}

// ctlEnv is one bot with one control toolset, over fake ports and the fake approval book.
type ctlEnv struct {
	t          *testing.T
	ctx        context.Context
	approvals  *itgApprovals
	workspaces *ctlWorkspaces
	tasks      *ctlTasks
	provider   application.ToolProviderFunc
	bot        models.Bot
	tool       outbound.Tool
}

// ctlBot is a bot with the given toolsets and a workdir outside the policy folders.
func ctlBot(t *testing.T, toolsets ...models.Toolset) models.Bot {
	t.Helper()
	bot, err := models.NewBot("alpha", models.BotSpec{
		Name: "alpha", Chat: models.ModelRef{ProviderID: "p1", Model: "m"}, Workdir: "/work/alpha", Toolsets: toolsets,
	})
	require.NoError(t, err)
	return bot
}

// newCtlEnv builds the environment over the provider, and checks the bot is offered exactly one tool.
func newCtlEnv(t *testing.T, provider application.ToolProviderFunc, toolset models.Toolset, approvals *itgApprovals,
	workspaces *ctlWorkspaces, tasks *ctlTasks) *ctlEnv {
	t.Helper()
	bot := ctlBot(t, toolset)
	registered := application.NewToolRegistry(provider).For(context.Background(), bot)
	require.Len(t, registered, 1)
	return &ctlEnv{
		t: t, ctx: context.Background(), approvals: approvals, workspaces: workspaces, tasks: tasks,
		provider: provider, bot: bot, tool: registered[0],
	}
}

// newWorkspaceEnv is the workspaces tool over the fake catalog and registry.
func newWorkspaceEnv(t *testing.T, ws *ctlWorkspaces) *ctlEnv {
	t.Helper()
	f := newSchFixture(t, false)
	approvals := newItgApprovals()
	gate := application.NewToolGate(approvals, f.notify)
	control, err := application.NewWorkspaceControl(application.WorkspaceControlDeps{
		Catalog: ws, Registry: ws, Gate: gate, Policy: ctlPolicy,
	})
	require.NoError(t, err)
	provider, err := tools.NewWorkspaceTools(control)
	require.NoError(t, err)
	return newCtlEnv(t, provider, models.ToolWorkspaces, approvals, ws, nil)
}

// newTaskEnv is the tasks tool over the fake catalog and task port.
func newTaskEnv(t *testing.T, ws *ctlWorkspaces, tasks *ctlTasks) *ctlEnv {
	t.Helper()
	f := newSchFixture(t, false)
	approvals := newItgApprovals()
	gate := application.NewToolGate(approvals, f.notify)
	control, err := application.NewTaskControl(application.TaskControlDeps{Catalog: ws, Tasks: tasks, Gate: gate, Protected: guard.SecretPath})
	require.NoError(t, err)
	provider, err := tools.NewTaskTools(control)
	require.NoError(t, err)
	return newCtlEnv(t, provider, models.ToolTasks, approvals, ws, tasks)
}

// call sends the tool call with the arguments as a map, the way the model sends them.
func (e *ctlEnv) call(args map[string]any) (string, error) {
	e.t.Helper()
	return callTool(e.t, e.tool, args)
}
