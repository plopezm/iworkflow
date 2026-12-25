package app

import (
	"context"
	"fmt"

	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
	tasksapplication "iworkflow/internal/modules/tasks/application"
	tasksmodels "iworkflow/internal/modules/tasks/domain/models"
)

// botTasks gives the bots the tasks of the app through the tasks use cases. The bots module reaches them only through its
// BotTasks port, mapped here in the composition root.
type botTasks struct {
	list   *tasksapplication.ListTasks
	get    *tasksapplication.GetTask
	create *tasksapplication.CreateTask
	start  *tasksapplication.StartTask
}

var _ botsoutbound.BotTasks = (*botTasks)(nil)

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

// botTaskOf maps a task to the basic state the bots see: the prompt, the images, the node, the agent and the limits stay in the app.
func botTaskOf(task tasksmodels.Task) botsoutbound.BotTask {
	mapped := botsoutbound.BotTask{
		ID:          task.ID.String(),
		WorkspaceID: task.WorkspaceID,
		Title:       task.Title,
		Status:      string(task.Status),
		CanStart:    task.Status.CanStart(),
		UpdatedAt:   task.UpdatedAt,
	}
	if task.Error != nil {
		mapped.Error = *task.Error
	}
	return mapped
}
