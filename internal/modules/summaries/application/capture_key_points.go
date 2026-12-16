package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"iworkflow/internal/modules/summaries/domain/models"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

// Errors of the key points capture.
var (
	// ErrTaskNotFound is returned when the task to capture does not exist.
	ErrTaskNotFound = errors.New("the task does not exist")
	// ErrNoKeyPoints is returned when no agent message of the task carries a summary block; nothing is saved.
	ErrNoKeyPoints = errors.New("no agent message of the task has a summary block")
)

// CaptureKeyPoints saves the key points of a finished task: the summary block the agent wrote at the end of its last
// message. It runs no agent; it only reads the messages the task already has.
type CaptureKeyPoints struct {
	tasks    outbound.TaskSource
	replies  outbound.ReplySource
	settings outbound.SettingStore
	store    outbound.KeyPointStore
	now      func() time.Time
}

// NewCaptureKeyPoints builds the use case. now stamps the saved points.
func NewCaptureKeyPoints(tasks outbound.TaskSource, replies outbound.ReplySource, settings outbound.SettingStore, store outbound.KeyPointStore, now func() time.Time) *CaptureKeyPoints {
	return &CaptureKeyPoints{tasks: tasks, replies: replies, settings: settings, store: store, now: now}
}

// Execute clears the saved key points of the task, then, when the switch is on, saves the summary block of its newest
// agent message that has one. The points are cleared first, so a capture that finds nothing leaves none behind and
// the summary uses the request of the task. A task that does not exist is returned before anything is cleared.
func (u *CaptureKeyPoints) Execute(ctx context.Context, taskID string) error {
	_, found, err := u.tasks.Get(ctx, taskID)
	if err != nil {
		return fmt.Errorf("load task %s: %w", taskID, err)
	}
	if !found {
		return fmt.Errorf("task %s: %w", taskID, ErrTaskNotFound)
	}
	if err := u.store.Delete(ctx, taskID); err != nil {
		return fmt.Errorf("clear the previous key points of task %s: %w", taskID, err)
	}
	enabled, err := u.settings.Enabled(ctx)
	if err != nil {
		return fmt.Errorf("read the summary setting: %w", err)
	}
	if !enabled {
		return nil
	}
	texts, err := u.replies.AssistantReplies(ctx, taskID)
	if err != nil {
		return fmt.Errorf("read the agent messages of task %s: %w", taskID, err)
	}
	points, ok := newestSummary(texts)
	if !ok {
		return fmt.Errorf("task %s: %w", taskID, ErrNoKeyPoints)
	}
	if err := u.store.Save(ctx, taskID, points, u.now()); err != nil {
		return fmt.Errorf("save the key points of task %s: %w", taskID, err)
	}
	return nil
}

// newestSummary scans the messages from the newest one and returns the summary block of the first that has one.
func newestSummary(texts []string) (string, bool) {
	for index := len(texts) - 1; index >= 0; index-- {
		if points, ok := models.ExtractSummary(texts[index]); ok {
			return points, true
		}
	}
	return "", false
}
