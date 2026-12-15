package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

// Errors of the key points capture.
var (
	// ErrTaskNotFound is returned when the task to capture does not exist.
	ErrTaskNotFound = errors.New("the task does not exist")
	// ErrNoTaskFolder is returned when the task has no folder an agent can run in.
	ErrNoTaskFolder = errors.New("the task has no folder to run the agent in")
	// ErrNoKeyPoints is returned when the agent answers with no key points; nothing is saved.
	ErrNoKeyPoints = errors.New("the agent gave no key points")
)

// CaptureKeyPoints asks the agent for the key points of a task, the short bullets of what it implemented, and saves
// them, so the work summaries can use them instead of asking the agent again.
type CaptureKeyPoints struct {
	tasks     outbound.TaskSource
	explainer outbound.Explainer
	store     outbound.KeyPointStore
	now       func() time.Time
}

// NewCaptureKeyPoints builds the use case. now stamps the saved points.
func NewCaptureKeyPoints(tasks outbound.TaskSource, explainer outbound.Explainer, store outbound.KeyPointStore, now func() time.Time) *CaptureKeyPoints {
	return &CaptureKeyPoints{tasks: tasks, explainer: explainer, store: store, now: now}
}

// Execute runs the agent in the folder of the task, without modifying any file, and replaces the saved key points
// with its answer. An agent failure or an empty answer saves nothing and is returned.
func (u *CaptureKeyPoints) Execute(ctx context.Context, taskID string) error {
	task, found, err := u.tasks.Get(ctx, taskID)
	if err != nil {
		return fmt.Errorf("load task %s: %w", taskID, err)
	}
	if !found {
		return fmt.Errorf("task %s: %w", taskID, ErrTaskNotFound)
	}
	if task.Dir == "" {
		return fmt.Errorf("task %s: %w", taskID, ErrNoTaskFolder)
	}
	changes, _ := u.tasks.Changes(ctx, taskID) //nolint:errcheck // The changes only enrich the prompt; the request alone is enough.
	callCtx, cancel := context.WithTimeout(ctx, explainTimeout)
	defer cancel()
	text, err := u.explainer.Explain(callCtx, task.Dir, buildKeyPointsPrompt(task, changes))
	if err != nil {
		return fmt.Errorf("explain the key points of task %s: %w", taskID, err)
	}
	points := strings.TrimSpace(text)
	if points == "" {
		return fmt.Errorf("task %s: %w", taskID, ErrNoKeyPoints)
	}
	if err := u.store.Save(ctx, taskID, points, u.now()); err != nil {
		return fmt.Errorf("save the key points of task %s: %w", taskID, err)
	}
	return nil
}

func buildKeyPointsPrompt(task outbound.TaskInfo, changes string) string {
	var prompt strings.Builder
	prompt.WriteString("List the key points of what this development task implemented, for a work report. Reply with 3 to 6 short bullet points, ")
	prompt.WriteString("each one line starting with \"- \" (no heading, no other text, no code blocks). ")
	prompt.WriteString("Write in the language of the task request. Do not modify any file.\n\n")
	fmt.Fprintf(&prompt, "Task title: %s\nStatus: %s\n\nTask request:\n%s\n", task.Title, task.Status, truncate(strings.TrimSpace(task.Prompt), maxPromptRunes))
	if strings.TrimSpace(changes) != "" {
		fmt.Fprintf(&prompt, "\nCommits and changed files:\n%s\n", truncate(strings.TrimSpace(changes), maxChangesRunes))
	}
	return prompt.String()
}
