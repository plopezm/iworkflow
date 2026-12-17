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
	// Workspace is the name of the workspace of the task; it is empty when it cannot be found.
	Workspace string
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

// AgentChoice is the agent that describes the tasks. An empty field means the default of the workspace. Model is
// "provider/model" and Thinking is the effort level; both only have meaning together with a Runtime.
type AgentChoice struct {
	Runtime  string
	Model    string
	Thinking string
}

// AgentCatalog lists what the user can pick as the agent of the summaries.
type AgentCatalog interface {
	// Runtimes returns the agents that are installed and can run a summary.
	Runtimes(ctx context.Context) ([]string, error)
	// Models returns the models of the runtime as "provider/model"; an unknown runtime has none.
	Models(ctx context.Context, runtime string) ([]string, error)
	// Thinking returns the effort levels the runtime supports, which the agents call thinking levels; an unknown
	// runtime has none.
	Thinking(ctx context.Context, runtime string) ([]string, error)
}

// SettingStore keeps the switch that makes the summaries use an agent to describe each task, and which agent it is.
type SettingStore interface {
	// Enabled reports whether the switch is on. It is off until it is turned on.
	Enabled(ctx context.Context) (bool, error)
	// SetEnabled stores the switch.
	SetEnabled(ctx context.Context, enabled bool) error
	// Choice returns the stored agent; both fields are empty until one is chosen.
	Choice(ctx context.Context) (AgentChoice, error)
	// SetChoice stores the agent.
	SetChoice(ctx context.Context, choice AgentChoice) error
}

// AgentRunner runs an agent once, in a folder, and gives back its last answer. It is used to write the entry of a task.
type AgentRunner interface {
	// Run sends the prompt to a new agent session that runs in dir, with the agent of choice, and returns its final
	// text. The session ends with the call.
	Run(ctx context.Context, dir string, prompt string, choice AgentChoice) (string, error)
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
	// Delete removes the file; a file that does not exist yields an error that matches fs.ErrNotExist.
	Delete(ctx context.Context, name string) error
}

// PDFRenderer converts the Markdown of a summary into a PDF document.
type PDFRenderer interface {
	Render(ctx context.Context, markdown string) ([]byte, error)
}
