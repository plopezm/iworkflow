package application

// ScheduleUseCases groups the schedule use cases, so the cronjob_manage tool and the module share one set.
type ScheduleUseCases struct {
	Create     *CreateSchedule
	List       *ListSchedules
	Edit       *EditSchedule
	Pause      *PauseSchedule
	Resume     *ResumeSchedule
	Delete     *DeleteSchedule
	RunNow     *RunScheduleNow
	Stop       *StopExecution
	Executions *ListExecutions
	InProgress *ListRunsInProgress
}

// NewScheduleUseCases builds every schedule use case on the same collaborators.
func NewScheduleUseCases(deps ScheduleDeps) ScheduleUseCases {
	return ScheduleUseCases{
		Create:     NewCreateSchedule(deps),
		List:       NewListSchedules(deps),
		Edit:       NewEditSchedule(deps),
		Pause:      NewPauseSchedule(deps),
		Resume:     NewResumeSchedule(deps),
		Delete:     NewDeleteSchedule(deps),
		RunNow:     NewRunScheduleNow(deps),
		Stop:       NewStopExecution(deps),
		Executions: NewListExecutions(deps),
		InProgress: NewListRunsInProgress(deps),
	}
}
