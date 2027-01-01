package outbound

import "iworkflow/internal/modules/tasks/domain/models"

// RunningRuntimeLocator tells which runtime runs the agent of a task, which may differ from the one the task asks for.
type RunningRuntimeLocator interface {
	// RunningRuntime returns the runtime the task was last started on; false when none is recorded.
	RunningRuntime(taskID models.TaskID) (models.RuntimeID, bool)
}
