// Package outbound declares what the summaries module needs from the rest of the application.
package outbound

import (
	"context"
	"time"
)

// TaskInfo is what a summary needs to know about a task.
type TaskInfo struct {
	ID        string
	Title     string
	Prompt    string
	Status    string
	UpdatedAt time.Time
	// Dir is the folder the agent runs in: the worktree of the task, or its repository when it has none.
	Dir string
}

// TaskSource lists the tasks.
type TaskSource interface {
	// List returns every task of every workspace.
	List(ctx context.Context) ([]TaskInfo, error)
	// Get returns one task; found is false when the task does not exist. The Dir of a task with no folder is empty.
	Get(ctx context.Context, taskID string) (TaskInfo, bool, error)
}

// Link is the reference of a task in an external system.
type Link struct {
	Label string
	URL   string
}

// LinkResolver finds the Jira issue of a task and, when it has none, its merge request. A task with neither
// yields the zero Link and no error.
type LinkResolver interface {
	Resolve(ctx context.Context, taskID string) (Link, error)
}

// ReplySource gives the messages the agent of a task wrote, read from the history of the task.
type ReplySource interface {
	// AssistantReplies returns the non-empty texts of the agent messages of the task, oldest first.
	AssistantReplies(ctx context.Context, taskID string) ([]string, error)
}

// SettingStore keeps the switch that asks the agent for a summary block in its last message.
type SettingStore interface {
	// Enabled reports whether the switch is on. It is off until it is turned on.
	Enabled(ctx context.Context) (bool, error)
	// SetEnabled stores the switch.
	SetEnabled(ctx context.Context, enabled bool) error
}

// KeyPointStore keeps the key points of each task: what the task did, written by the agent when the task finishes.
type KeyPointStore interface {
	// Save replaces the key points of the task, stamped with the time they were written.
	Save(ctx context.Context, taskID string, points string, at time.Time) error
	// Get returns the key points of the task; found is false when none were saved.
	Get(ctx context.Context, taskID string) (string, bool, error)
	// Delete removes the key points of the task. Deleting a task without saved points, or a task that does not exist,
	// is not an error.
	Delete(ctx context.Context, taskID string) error
}

// StoredSummary is a generated summary kept on disk.
type StoredSummary struct {
	Name      string
	CreatedAt time.Time
	Size      int64
}

// SummaryStore keeps the generated Markdown files.
type SummaryStore interface {
	Save(ctx context.Context, name string, content []byte) error
	List(ctx context.Context) ([]StoredSummary, error)
	Read(ctx context.Context, name string) ([]byte, error)
}

// PDFRenderer converts the Markdown of a summary into a PDF document.
type PDFRenderer interface {
	Render(ctx context.Context, markdown string) ([]byte, error)
}
