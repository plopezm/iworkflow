package application

import (
	"sync"

	"iworkflow/internal/modules/tasks/domain/models"
)

// RetryWatch marks the tasks whose agent the usage-limit sweep has just restarted and that have not completed a
// turn yet. An exit inside that window means the retry failed, so the task must go back on the retry schedule. An
// exit outside it (finish, discard, reset or a crash) keeps its usual meaning.
type RetryWatch struct {
	mu   sync.Mutex
	open map[models.TaskID]struct{}
}

// NewRetryWatch builds a watch with no open window.
func NewRetryWatch() *RetryWatch {
	return &RetryWatch{open: make(map[models.TaskID]struct{})}
}

// Open records that the sweep restarted the agent of the task.
func (w *RetryWatch) Open(id models.TaskID) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.open[id] = struct{}{}
}

// Close ends the retry window of the task.
func (w *RetryWatch) Close(id models.TaskID) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.open, id)
}

// Active reports whether the task is inside a retry window. A nil watch is never active.
func (w *RetryWatch) Active(id models.TaskID) bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, open := w.open[id]
	return open
}
