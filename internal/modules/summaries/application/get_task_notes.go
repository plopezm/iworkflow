package application

import (
	"context"
	"fmt"
	"strings"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

// TaskNotes is what the notes tab of a task shows: the task and the key points saved for it.
type TaskNotes struct {
	Task outbound.TaskInfo
	// Points are the saved key points, trimmed; empty when none were saved.
	Points string
}

// GetTaskNotes reads the notes of one task. It runs no agent: the notes are the key points saved when the task finished.
type GetTaskNotes struct {
	tasks  outbound.TaskSource
	points outbound.KeyPointStore
}

// NewGetTaskNotes builds the use case on the task source and the key point store.
func NewGetTaskNotes(tasks outbound.TaskSource, points outbound.KeyPointStore) *GetTaskNotes {
	return &GetTaskNotes{tasks: tasks, points: points}
}

// Execute returns the task and its saved notes. A task that does not exist is ErrTaskNotFound; a task with no saved
// notes is not an error, its Points are empty.
func (u *GetTaskNotes) Execute(ctx context.Context, taskID string) (TaskNotes, error) {
	task, found, err := u.tasks.Get(ctx, taskID)
	if err != nil {
		return TaskNotes{}, fmt.Errorf("load task %s: %w", taskID, err)
	}
	if !found {
		return TaskNotes{}, fmt.Errorf("task %s: %w", taskID, ErrTaskNotFound)
	}
	points, _, err := u.points.Get(ctx, taskID)
	if err != nil {
		return TaskNotes{}, fmt.Errorf("read the notes of task %s: %w", taskID, err)
	}
	return TaskNotes{Task: task, Points: strings.TrimSpace(points)}, nil
}
