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

// Execute clears the saved key points of the task, then runs the agent in its folder, without modifying any file, and
// saves its answer. The points are cleared first, so a failed capture (an agent failure, an empty answer, or a task
// with no folder) leaves none behind and the summary explains the task with the agent. A task that does not exist is
// returned before anything is cleared.
func (u *CaptureKeyPoints) Execute(ctx context.Context, taskID string) error {
	task, found, err := u.tasks.Get(ctx, taskID)
	if err != nil {
		return fmt.Errorf("load task %s: %w", taskID, err)
	}
	if !found {
		return fmt.Errorf("task %s: %w", taskID, ErrTaskNotFound)
	}
	if err := u.store.Delete(ctx, taskID); err != nil {
		return fmt.Errorf("clear the previous key points of task %s: %w", taskID, err)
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
	writeUntrustedData(&prompt, task, changes)
	return prompt.String()
}
