package models

import (
	"fmt"
	"time"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// maxStoredOutputBytes caps the output kept for one run; a longer output is cut and says so.
const maxStoredOutputBytes = 64 << 10

// Origin says what started a run.
type Origin string

const (
	// OriginScheduled is a run the clock started.
	OriginScheduled Origin = "scheduled"
	// OriginManual is a run someone asked for now.
	OriginManual Origin = "manual"
)

// ExecutionStatus is where a run stands.
type ExecutionStatus string

const (
	// ExecutionRunning is a run in progress.
	ExecutionRunning ExecutionStatus = "running"
	// ExecutionSucceeded is a run whose model answered.
	ExecutionSucceeded ExecutionStatus = "succeeded"
	// ExecutionFailed is a run that ended with an error.
	ExecutionFailed ExecutionStatus = "failed"
	// ExecutionStopped is a run ended on request, or because the process shut down.
	ExecutionStopped ExecutionStatus = "stopped"
	// ExecutionSkipped is a due run that did not start, with the reason in Error.
	ExecutionSkipped ExecutionStatus = "skipped"
)

// Execution is one run of a schedule, kept as history. The output and the error are what the run produced.
type Execution struct {
	id         string
	scheduleID string
	botID      string
	origin     Origin
	status     ExecutionStatus
	startedAt  time.Time
	finishedAt time.Time
	sessionID  string
	output     string
	errText    string
}

// NewExecution records a run that starts now.
func NewExecution(id string, scheduleID string, botID string, origin Origin, now time.Time) (Execution, error) {
	if err := checkExecutionIDs(id, scheduleID, botID); err != nil {
		return Execution{}, err
	}
	if origin != OriginScheduled && origin != OriginManual {
		return Execution{}, fmt.Errorf("%w: %q is not an origin", berrors.ErrInvalidSchedule, origin)
	}
	return Execution{id: id, scheduleID: scheduleID, botID: botID, origin: origin, status: ExecutionRunning, startedAt: now}, nil
}

// SkippedExecution records a due run that did not start, and why. It is finished at once.
func SkippedExecution(id string, scheduleID string, botID string, origin Origin, now time.Time, reason string) (Execution, error) {
	execution, err := NewExecution(id, scheduleID, botID, origin, now)
	if err != nil {
		return Execution{}, err
	}
	execution.status = ExecutionSkipped
	execution.finishedAt = now
	execution.errText = reason
	return execution, nil
}

// RestoreExecution rebuilds a stored run, validating its ids, origin and status.
func RestoreExecution(id string, scheduleID string, botID string, origin Origin, status ExecutionStatus, startedAt time.Time, finishedAt time.Time, sessionID string, output string, errText string) (Execution, error) {
	execution, err := NewExecution(id, scheduleID, botID, origin, startedAt)
	if err != nil {
		return Execution{}, err
	}
	switch status {
	case ExecutionRunning, ExecutionSucceeded, ExecutionFailed, ExecutionStopped, ExecutionSkipped:
	default:
		return Execution{}, fmt.Errorf("%w: %q is not a status", berrors.ErrInvalidSchedule, status)
	}
	execution.status = status
	execution.finishedAt = finishedAt
	execution.sessionID = sessionID
	execution.output = output
	execution.errText = errText
	return execution, nil
}

// Finish ends a run that was running. The status must be succeeded, failed or stopped. The output is cut to the stored
// size on a rune boundary, and the cut is said in the text.
func (e Execution) Finish(status ExecutionStatus, now time.Time, sessionID string, output string, errText string) (Execution, error) {
	if e.status != ExecutionRunning {
		return Execution{}, fmt.Errorf("%w: the run already finished", berrors.ErrInvalidSchedule)
	}
	switch status {
	case ExecutionSucceeded, ExecutionFailed, ExecutionStopped:
	default:
		return Execution{}, fmt.Errorf("%w: %q does not end a run", berrors.ErrInvalidSchedule, status)
	}
	e.status = status
	e.finishedAt = now
	e.sessionID = sessionID
	e.output = truncateOutput(output)
	e.errText = errText
	return e, nil
}

// FailInterrupted marks a run that was still running when the process started again.
func (e Execution) FailInterrupted(now time.Time, reason string) Execution {
	e.status = ExecutionFailed
	e.finishedAt = now
	e.errText = reason
	return e
}

func checkExecutionIDs(id string, scheduleID string, botID string) error {
	for _, value := range []string{id, scheduleID, botID} {
		if err := ValidateID(value); err != nil {
			return fmt.Errorf("%w: %w", berrors.ErrInvalidSchedule, err)
		}
	}
	return nil
}

func truncateOutput(output string) string {
	if len(output) <= maxStoredOutputBytes {
		return output
	}
	cut := maxStoredOutputBytes
	for cut > 0 && !utf8.RuneStart(output[cut]) {
		cut--
	}
	return output[:cut] + "\n[truncated: the output was longer than the stored limit]"
}

// ID is the identifier of the run.
func (e Execution) ID() string { return e.id }

// ScheduleID is the schedule the run belongs to.
func (e Execution) ScheduleID() string { return e.scheduleID }

// BotID is the bot that ran it.
func (e Execution) BotID() string { return e.botID }

// Origin says whether the clock or a person started the run.
func (e Execution) Origin() Origin { return e.origin }

// Status is where the run stands.
func (e Execution) Status() ExecutionStatus { return e.status }

// StartedAt is when the run started.
func (e Execution) StartedAt() time.Time { return e.startedAt }

// FinishedAt is when the run ended; zero while it runs.
func (e Execution) FinishedAt() time.Time { return e.finishedAt }

// SessionID is the session of the bot's file that holds the run's messages, when the run got that far.
func (e Execution) SessionID() string { return e.sessionID }

// Output is the answer of the run, cut to the stored size.
func (e Execution) Output() string { return e.output }

// Error is the reason the run failed, stopped or was skipped; empty otherwise.
func (e Execution) Error() string { return e.errText }
