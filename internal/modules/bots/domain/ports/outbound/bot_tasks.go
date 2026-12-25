package outbound

import (
	"context"
	"time"
)

// BotTask is a task as the bots see it: its basic state. The prompt, the images, the node, the agent overrides and the limits
// do not cross this port.
type BotTask struct {
	ID          string
	WorkspaceID string
	Title       string
	// Status is the status name of the app ("backlog", "running", ...). The bots show it and never interpret it.
	Status string
	// Error is the failure message the app keeps for the task, empty when there is none.
	Error string
	// CanStart says the task may start now: only a backlog task may.
	CanStart  bool
	UpdatedAt time.Time
}

// BotNewTask is the input of a new task: its workspace, its title (empty lets the app take it from the prompt), its prompt, and
// whether it starts right away.
type BotNewTask struct {
	WorkspaceID string
	Title       string
	Prompt      string
	StartNow    bool
}

// BotCreatedTask is a task just created. When a start was asked and failed, StartError holds the failure and the task stays in
// backlog, so it can be started again.
type BotCreatedTask struct {
	Task       BotTask
	StartError string
}

// BotTasks gives the bots the tasks of the app. The bots module never imports the tasks module: the composition root
// (internal/app) implements this port over the tasks use cases.
type BotTasks interface {
	// ListTasks lists the unfinished tasks, newest first. A blank workspace id means every workspace.
	ListTasks(ctx context.Context, workspaceID string) ([]BotTask, error)
	// GetTask returns one task. It fails when the task does not exist.
	GetTask(ctx context.Context, id string) (BotTask, error)
	// CreateTask stores a task in backlog, and starts it too when StartNow is set.
	CreateTask(ctx context.Context, input BotNewTask) (BotCreatedTask, error)
	// StartTask starts a task in backlog and returns it.
	StartTask(ctx context.Context, id string) (BotTask, error)
}
