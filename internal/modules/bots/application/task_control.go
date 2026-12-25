package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// TaskControlDeps are the collaborators of the tasks tool. Catalog names the workspaces, Tasks is the app's tasks, and Gate asks for
// each write.
type TaskControlDeps struct {
	Catalog outbound.WorkspaceCatalog
	Tasks   outbound.BotTasks
	Gate    *ToolGate
	// Protected says whether a path of a diff names a file whose contents a bot never sees.
	Protected func(path string) bool
}

// TaskControl lists and reads the tasks, and creates and starts them. Reads run at once. A create and a start are writes: each goes
// through the gate, and a create that also starts is one approval for the whole start.
type TaskControl struct{ deps TaskControlDeps }

// NewTaskControl builds the use case. It fails when a collaborator is missing.
func NewTaskControl(deps TaskControlDeps) (*TaskControl, error) {
	if deps.Catalog == nil || deps.Tasks == nil || deps.Gate == nil || deps.Protected == nil {
		return nil, fmt.Errorf("%w: the task tools need a catalog, the tasks, the tool gate and the protected-file rule", berrors.ErrInvalidToolCall)
	}
	return &TaskControl{deps: deps}, nil
}

// List returns the unfinished tasks, optionally of one workspace. A workspace that is not registered is an error.
func (u *TaskControl) List(ctx context.Context, workspaceID string) ([]outbound.BotTask, error) {
	if workspaceID != "" {
		if _, err := u.workspaceName(ctx, workspaceID); err != nil {
			return nil, err
		}
	}
	tasks, err := u.deps.Tasks.ListTasks(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	return tasks, nil
}

// Read returns the basic state of one task.
func (u *TaskControl) Read(ctx context.Context, id string) (outbound.BotTask, error) {
	if !validControlID(id) {
		return outbound.BotTask{}, fmt.Errorf("%w: the task id must be a UUID", berrors.ErrInvalidToolCall)
	}
	task, err := u.deps.Tasks.GetTask(ctx, id)
	if err != nil {
		return outbound.BotTask{}, fmt.Errorf("read task: %w", err)
	}
	return task, nil
}

// taskCreateArgs are the arguments of a new task as the gate describes and the run executes them.
type taskCreateArgs struct {
	WorkspaceID string `json:"workspace_id"`
	Title       string `json:"title"`
	Prompt      string `json:"prompt"`
	StartNow    bool   `json:"start_now"`
}

// taskStartArgs are the arguments of a start as the gate describes and the run executes them. The title and the prompt are the
// ones the user reads before deciding, so a change to either leaves the approval without a match.
type taskStartArgs struct {
	TaskID string `json:"task_id"`
	Title  string `json:"title"`
	Prompt string `json:"prompt"`
}

// taskSendArgs are the arguments of a correction as the gate describes and the run executes them.
type taskSendArgs struct {
	TaskID  string `json:"task_id"`
	Message string `json:"message"`
}

// Create stores a task in a registered workspace, and starts it when input.StartNow is set. Before it asks, it refuses an unknown
// workspace, an empty prompt and a title that is too long. A create with start is one approval: its scope and summary say it
// starts and runs an agent. Its detail holds the whole prompt.
func (u *TaskControl) Create(ctx context.Context, botID string, input outbound.BotNewTask) (outbound.BotCreatedTask, error) {
	if !validControlID(input.WorkspaceID) {
		return outbound.BotCreatedTask{}, fmt.Errorf("%w: the workspace id must be a UUID", berrors.ErrInvalidToolCall)
	}
	workspace, err := u.workspaceName(ctx, input.WorkspaceID)
	if err != nil {
		return outbound.BotCreatedTask{}, err
	}
	title := strings.TrimSpace(input.Title)
	if utf8.RuneCountInString(title) > maxControlTitleRunes {
		return outbound.BotCreatedTask{}, fmt.Errorf("%w: the title is longer than %d characters", berrors.ErrInvalidToolCall, maxControlTitleRunes)
	}
	prompt := strings.TrimSpace(input.Prompt)
	if prompt == "" {
		return outbound.BotCreatedTask{}, fmt.Errorf("%w: the prompt is empty", berrors.ErrInvalidToolCall)
	}
	canonical, err := json.Marshal(taskCreateArgs{WorkspaceID: input.WorkspaceID, Title: title, Prompt: prompt, StartNow: input.StartNow})
	if err != nil {
		return outbound.BotCreatedTask{}, fmt.Errorf("encode the task: %w", err)
	}
	shown := title
	if shown == "" {
		shown = "(title taken from the prompt)"
	}
	scope := "tasks:create:" + input.WorkspaceID
	headline := "Create the task \"" + shown + "\" in the workspace " + workspace
	if input.StartNow {
		scope = "tasks:launch:" + input.WorkspaceID
		headline = "Create the task \"" + shown + "\" in the workspace " + workspace + " and start it: it will start and run an agent"
	}
	call, err := buildControlCall(botID, scope, headline, canonical)
	if err != nil {
		return outbound.BotCreatedTask{}, err
	}
	var created outbound.BotCreatedTask
	_, err = u.deps.Gate.Run(ctx, call, func(ctx context.Context) (string, error) {
		var executed taskCreateArgs
		if err := json.Unmarshal(canonical, &executed); err != nil {
			return "", fmt.Errorf("decode the task: %w", err)
		}
		result, err := u.deps.Tasks.CreateTask(ctx, outbound.BotNewTask{
			WorkspaceID: executed.WorkspaceID, Title: executed.Title, Prompt: executed.Prompt, StartNow: executed.StartNow,
		})
		if err != nil {
			return "", fmt.Errorf("create task: %w", err)
		}
		created = result
		return "", nil
	})
	if err != nil {
		return outbound.BotCreatedTask{}, err
	}
	return created, nil
}

// Send sends a correction to a task whose agent is alive, so the agent works on it. It refuses before asking: a task that takes no
// message, an empty message, and a message too long to show whole (it is never cut). The scope is the task, so an allow-always answer
// covers that task alone.
func (u *TaskControl) Send(ctx context.Context, botID string, id string, message string) error {
	task, err := u.Read(ctx, id)
	if err != nil {
		return err
	}
	if !task.CanSend {
		return fmt.Errorf("%w: the task is %s, and only a task with a live agent takes a message", berrors.ErrInvalidToolCall, task.Status)
	}
	text := strings.TrimSpace(message)
	if text == "" {
		return fmt.Errorf("%w: the message is empty", berrors.ErrInvalidToolCall)
	}
	if utf8.RuneCountInString(text) > maxCorrectionRunes {
		return fmt.Errorf("%w: the message is longer than %d characters; send it in parts", berrors.ErrInvalidToolCall, maxCorrectionRunes)
	}
	workspace, err := u.workspaceName(ctx, task.WorkspaceID)
	if err != nil {
		return err
	}
	canonical, err := json.Marshal(taskSendArgs{TaskID: id, Message: text})
	if err != nil {
		return fmt.Errorf("encode the correction: %w", err)
	}
	headline := "Send a correction to the task \"" + ReadableText(task.Title) + "\" in the workspace " + workspace +
		": the agent receives it and works on it"
	call, err := buildControlCall(botID, "tasks:send:"+id, headline, canonical)
	if err != nil {
		return err
	}
	_, err = u.deps.Gate.Run(ctx, call, func(ctx context.Context) (string, error) {
		var executed taskSendArgs
		if err := json.Unmarshal(canonical, &executed); err != nil {
			return "", fmt.Errorf("decode the correction: %w", err)
		}
		if err := u.deps.Tasks.SendMessage(ctx, executed.TaskID, executed.Message); err != nil {
			return "", fmt.Errorf("send message: %w", err)
		}
		return "", nil
	})
	return err
}

// Start starts one task that is in backlog. A task that is not in backlog is refused before asking. The scope is the task plus a digest
// of its title and prompt, so an allow-always answer covers the task only as it is now: a change to either ends the match. The
// arguments hold the title and the prompt too, so a one-time answer ends the same way. The detail holds the whole prompt.
func (u *TaskControl) Start(ctx context.Context, botID string, id string) (outbound.BotTask, error) {
	task, err := u.Read(ctx, id)
	if err != nil {
		return outbound.BotTask{}, err
	}
	if !task.CanStart {
		return outbound.BotTask{}, fmt.Errorf("%w: the task is %s, and only a task in backlog starts", berrors.ErrInvalidToolCall, task.Status)
	}
	workspace, err := u.workspaceName(ctx, task.WorkspaceID)
	if err != nil {
		return outbound.BotTask{}, err
	}
	canonical, err := json.Marshal(taskStartArgs{TaskID: id, Title: task.Title, Prompt: task.Prompt})
	if err != nil {
		return outbound.BotTask{}, fmt.Errorf("encode the start: %w", err)
	}
	headline := "Start the task \"" + ReadableText(task.Title) + "\" in the workspace " + workspace +
		": it will create its worktree and run an agent"
	scope := "tasks:start:" + id + ":" + digestScopePart(task.Title+"\x00"+task.Prompt)
	call, err := buildControlCall(botID, scope, headline, canonical)
	if err != nil {
		return outbound.BotTask{}, err
	}
	var started outbound.BotTask
	_, err = u.deps.Gate.Run(ctx, call, func(ctx context.Context) (string, error) {
		var executed taskStartArgs
		if err := json.Unmarshal(canonical, &executed); err != nil {
			return "", fmt.Errorf("decode the start: %w", err)
		}
		result, err := u.deps.Tasks.StartTask(ctx, executed.TaskID)
		if err != nil {
			return "", fmt.Errorf("start task: %w", err)
		}
		started = result
		return "", nil
	})
	if err != nil {
		return outbound.BotTask{}, err
	}
	return started, nil
}

// workspaceName returns the name of a registered workspace. A workspace that is not registered is berrors.ErrWorkspaceNotFound.
func (u *TaskControl) workspaceName(ctx context.Context, id string) (string, error) {
	refs, err := u.deps.Catalog.ListWorkspaces(ctx)
	if err != nil {
		return "", fmt.Errorf("list workspaces: %w", err)
	}
	for _, ref := range refs {
		if ref.ID == id {
			return ReadableText(ref.Name), nil
		}
	}
	return "", fmt.Errorf("%w: %s", berrors.ErrWorkspaceNotFound, id)
}
