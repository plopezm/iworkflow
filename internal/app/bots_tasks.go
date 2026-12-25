package app

import (
	"context"
	"fmt"

	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
	tasksapplication "iworkflow/internal/modules/tasks/application"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
	tasksdi "iworkflow/internal/modules/tasks/infrastructure/di"
)

// botTasks gives the bots the tasks of the app through the tasks use cases. The bots module reaches them only through its
// BotTasks port, mapped here in the composition root.
type botTasks struct {
	list   *tasksapplication.ListTasks
	get    *tasksapplication.GetTask
	create *tasksapplication.CreateTask
	start  *tasksapplication.StartTask
	diff   *tasksapplication.GetTaskDiff
	send   *tasksapplication.SendMessage
	// events reads the history of a task, where the messages of its agent are; flush waits until the events the agents reported
	// are persisted, so the last message is in the history.
	events *tasksapplication.GetTaskEvents
	flush  func()
}

var _ botsoutbound.BotTasks = (*botTasks)(nil)

// newBotTasks maps the use cases of the tasks module to the port the bots use.
func newBotTasks(tasks *tasksdi.Module) *botTasks {
	return &botTasks{
		list: tasks.List, get: tasks.Get, create: tasks.Create, start: tasks.Start,
		diff: tasks.GetDiff, send: tasks.Send,
		events: tasksapplication.NewGetTaskEvents(tasks.Lifecycle.Repository()), flush: tasks.FlushEvents,
	}
}

// TaskMessages returns the last limit messages the agent of a task wrote, oldest first. A message that failed carries its error.
func (b *botTasks) TaskMessages(ctx context.Context, id string, limit int) ([]string, error) {
	parsed, err := tasksmodels.ParseTaskID(id)
	if err != nil {
		return nil, fmt.Errorf("task id: %w", err)
	}
	if b.flush != nil {
		b.flush()
	}
	events, err := b.events.Execute(ctx, parsed, nil)
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	var newest []string
	for i := len(events) - 1; i >= 0 && len(newest) < limit; i-- {
		kind, ok := events[i].Kind.(tasksmodels.AgentEventKind)
		if !ok {
			continue
		}
		message, ok := kind.Event.(tasksmodels.AssistantMessage)
		if !ok {
			continue
		}
		text := message.Text
		if message.Error != nil && *message.Error != "" {
			text += "\nerror: " + *message.Error
		}
		newest = append(newest, text)
	}
	for i, j := 0, len(newest)-1; i < j; i, j = i+1, j-1 {
		newest[i], newest[j] = newest[j], newest[i]
	}
	return newest, nil
}

// TaskDiff returns the diff of a task against its base, as the app's diff tab reads it.
func (b *botTasks) TaskDiff(ctx context.Context, id string) (botsoutbound.BotTaskDiff, error) {
	parsed, err := tasksmodels.ParseTaskID(id)
	if err != nil {
		return botsoutbound.BotTaskDiff{}, fmt.Errorf("task id: %w", err)
	}
	diff, err := b.diff.Execute(ctx, parsed)
	if err != nil {
		return botsoutbound.BotTaskDiff{}, fmt.Errorf("read diff: %w", err)
	}
	return botsoutbound.BotTaskDiff{Stat: diff.Stat, Patch: diff.Patch, Truncated: diff.Truncated}, nil
}

// SendMessage sends a correction to the agent of a task. A working agent takes it as a follow-up, queued after its current step; an
// idle one takes it as a new prompt.
func (b *botTasks) SendMessage(ctx context.Context, id string, message string) error {
	parsed, err := tasksmodels.ParseTaskID(id)
	if err != nil {
		return fmt.Errorf("task id: %w", err)
	}
	if err := b.send.Execute(ctx, parsed, message, nil, tasksmodels.MessageModeFollowUp); err != nil {
		return fmt.Errorf("send message: %w", err)
	}
	return nil
}

// ListTasks lists the unfinished tasks, of one workspace when workspaceID is not blank.
func (b *botTasks) ListTasks(ctx context.Context, workspaceID string) ([]botsoutbound.BotTask, error) {
	var filter *string
	if workspaceID != "" {
		filter = &workspaceID
	}
	tasks, err := b.list.Execute(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	listed := make([]botsoutbound.BotTask, 0, len(tasks))
	for _, task := range tasks {
		listed = append(listed, botTaskOf(task))
	}
	return listed, nil
}

// GetTask returns one task. A malformed id is refused before the use case runs.
func (b *botTasks) GetTask(ctx context.Context, id string) (botsoutbound.BotTask, error) {
	parsed, err := tasksmodels.ParseTaskID(id)
	if err != nil {
		return botsoutbound.BotTask{}, fmt.Errorf("task id: %w", err)
	}
	task, err := b.get.Execute(ctx, parsed)
	if err != nil {
		return botsoutbound.BotTask{}, fmt.Errorf("read task: %w", err)
	}
	return botTaskOf(task), nil
}

// CreateTask creates the task with the defaults of the app: the priority, the limits, the agent and the node are the defaults.
// A start that fails after the task was stored is reported in StartError, and the task stays in backlog.
func (b *botTasks) CreateTask(ctx context.Context, input botsoutbound.BotNewTask) (botsoutbound.BotCreatedTask, error) {
	created, err := b.create.Execute(ctx, tasksmodels.NewTask{
		WorkspaceID: input.WorkspaceID, Title: input.Title, Prompt: input.Prompt, StartNow: input.StartNow,
	})
	if err != nil {
		return botsoutbound.BotCreatedTask{}, fmt.Errorf("create task: %w", err)
	}
	result := botsoutbound.BotCreatedTask{Task: botTaskOf(created.Task)}
	if created.StartError != nil {
		result.StartError = created.StartError.Error()
	}
	return result, nil
}

// StartTask starts a task in backlog. A malformed id is refused before the use case runs.
func (b *botTasks) StartTask(ctx context.Context, id string) (botsoutbound.BotTask, error) {
	parsed, err := tasksmodels.ParseTaskID(id)
	if err != nil {
		return botsoutbound.BotTask{}, fmt.Errorf("task id: %w", err)
	}
	started, err := b.start.Execute(ctx, parsed)
	if err != nil {
		return botsoutbound.BotTask{}, fmt.Errorf("start task: %w", err)
	}
	return botTaskOf(started), nil
}

// botTaskOf maps a task to the basic state the bots see: the images, the node, the agent and the limits stay in the app. The prompt
// crosses only for a start approval; a message is offered in the states where the app's own screen offers one.
func botTaskOf(task tasksmodels.Task) botsoutbound.BotTask {
	mapped := botsoutbound.BotTask{
		ID:          task.ID.String(),
		WorkspaceID: task.WorkspaceID,
		Title:       task.Title,
		Prompt:      task.Prompt,
		Status:      string(task.Status),
		CanStart:    task.Status.CanStart(),
		CanSend:     task.Status.AcceptsMessages(),
		UpdatedAt:   task.UpdatedAt,
	}
	if task.Error != nil {
		mapped.Error = *task.Error
	}
	return mapped
}
