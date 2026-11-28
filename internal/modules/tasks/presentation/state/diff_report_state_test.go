package state_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"iworkflow/internal/modules/tasks/presentation/state"
)

// The printable report reads the explanation the diff explanation job has produced so far. The phase is derived from
// the request, the explanation snapshot and the failure the handler found; the Go screen state has no timers.

func TestIdleWhenNothingWasRequested(t *testing.T) {
	t.Parallel()

	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhaseIdle}, state.PhaseFor(state.ReportRequestNone, nil, ""))
}

func TestPlainReportIgnoresTheExplanationAndTheFailure(t *testing.T) {
	t.Parallel()

	explanation := state.Explanation{Overview: "x", Complete: true}
	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhasePlain}, state.PhaseFor(state.ReportRequestPlain, &explanation, "boom"))
}

func TestExplainedWaitsWhileThereIsNoOverviewYet(t *testing.T) {
	t.Parallel()

	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhaseWaiting}, state.PhaseFor(state.ReportRequestExplained, nil, ""))
	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhaseWaiting}, state.PhaseFor(state.ReportRequestExplained, &state.Explanation{Total: 3}, ""))
}

func TestExplainedShowsProgressOnceTheOverviewIsThere(t *testing.T) {
	t.Parallel()

	explanation := state.Explanation{Overview: "Resumen", Total: 3, Done: 1}
	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhaseProgress, Explanation: explanation}, state.PhaseFor(state.ReportRequestExplained, &explanation, ""))
}

func TestExplainedIsReadyWhenEveryFileIsDone(t *testing.T) {
	t.Parallel()

	explanation := state.Explanation{Overview: "Resumen", Total: 2, Done: 2, Complete: true}
	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhaseReady, Explanation: explanation}, state.PhaseFor(state.ReportRequestExplained, &explanation, ""))
}

func TestExplainedFailsWithTheFailureTheHandlerFound(t *testing.T) {
	t.Parallel()

	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhaseFailed, Error: "boom"}, state.PhaseFor(state.ReportRequestExplained, nil, "boom"))
	explanation := state.Explanation{Overview: "Resumen", Total: 2, Done: 1}
	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhaseFailed, Error: "boom"}, state.PhaseFor(state.ReportRequestExplained, &explanation, "boom"))
}

func TestAFailedJobIsFailedWithItsFailure(t *testing.T) {
	t.Parallel()

	explanation := state.Explanation{Failed: true}
	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhaseFailed, Error: "boom"}, state.PhaseFor(state.ReportRequestExplained, &explanation, "boom"))
}

func TestOnlyTheWaitingPhaseIsWaiting(t *testing.T) {
	t.Parallel()

	assert.True(t, state.ReportPhase{Kind: state.ReportPhaseWaiting}.IsWaiting())
	assert.True(t, state.ReportPhase{Kind: state.ReportPhaseWaiting}.IsBusy())
	assert.False(t, state.ReportPhase{Kind: state.ReportPhaseIdle}.IsWaiting())
	assert.False(t, state.ReportPhase{Kind: state.ReportPhasePlain}.IsWaiting())
	assert.False(t, state.ReportPhase{Kind: state.ReportPhaseProgress}.IsWaiting())
	assert.False(t, state.ReportPhase{Kind: state.ReportPhaseReady}.IsWaiting())
	assert.False(t, state.ReportPhase{Kind: state.ReportPhaseFailed, Error: "e"}.IsWaiting())
}

func TestPollingCoversWaitingAndProgress(t *testing.T) {
	t.Parallel()

	assert.True(t, state.ReportPhase{Kind: state.ReportPhaseWaiting}.IsPolling())
	assert.True(t, state.ReportPhase{Kind: state.ReportPhaseProgress}.IsPolling())
	assert.False(t, state.ReportPhase{Kind: state.ReportPhaseReady}.IsPolling())
	assert.False(t, state.ReportPhase{Kind: state.ReportPhasePlain}.IsPolling())
	assert.False(t, state.ReportPhase{Kind: state.ReportPhaseFailed, Error: "e"}.IsPolling())
}

func TestTheReportIsRenderedInThePlainProgressAndReadyPhases(t *testing.T) {
	t.Parallel()

	assert.True(t, state.ReportPhase{Kind: state.ReportPhasePlain}.HasReport())
	assert.True(t, state.ReportPhase{Kind: state.ReportPhaseProgress}.HasReport())
	assert.True(t, state.ReportPhase{Kind: state.ReportPhaseReady}.HasReport())
	assert.False(t, state.ReportPhase{Kind: state.ReportPhaseWaiting}.HasReport())
	assert.False(t, state.ReportPhase{Kind: state.ReportPhaseFailed, Error: "e"}.HasReport())
	assert.False(t, state.ReportPhase{Kind: state.ReportPhaseIdle}.HasReport())
}

func TestAnOpenPlainReportIsThePlainPhase(t *testing.T) {
	t.Parallel()

	report := state.DiffReport{TaskID: "task-1"}.OpenPlain()
	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhasePlain}, report.Phase())
}

func TestClosingAnOpenReportReturnsToIdleAndForgetsItsExplanation(t *testing.T) {
	t.Parallel()

	explanation := state.Explanation{Overview: "x"}
	report := state.DiffReport{TaskID: "task-1"}.RequestExplanation().WithExplanation(explanation).WithFailure("boom").Close()

	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhaseIdle}, report.Phase())
	assert.Nil(t, report.Explanation)
	assert.Empty(t, report.Failure)
}

func TestAskingForAnExplanationWaitsForTheFirstSnapshot(t *testing.T) {
	t.Parallel()

	report := state.DiffReport{TaskID: "task-1"}.RequestExplanation()

	assert.Equal(t, state.ReportRequestExplained, report.Request)
	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhaseWaiting}, report.Phase())
}

func TestTheSnapshotOfTheJobDecidesThePhase(t *testing.T) {
	t.Parallel()

	progress := state.Explanation{Overview: "Resumen", Total: 2, Done: 1}
	report := state.DiffReport{TaskID: "task-1"}.RequestExplanation().WithExplanation(progress)

	assert.Equal(t, state.ReportPhase{Kind: state.ReportPhaseProgress, Explanation: progress}, report.Phase())
}

func TestTheExplanationExposesTheNoteOfEachHunkAndTheSummaryOfEachFile(t *testing.T) {
	t.Parallel()

	explanation := state.Explanation{Files: map[string]state.FileNotes{
		"src/a.rs": {Summary: "resumen", Hunks: map[int]string{2: "segundo"}},
	}}

	assert.Equal(t, "segundo", explanation.NoteFor("src/a.rs", 2))
	assert.Empty(t, explanation.NoteFor("src/a.rs", 1))
	assert.Empty(t, explanation.NoteFor("other.rs", 2))
	assert.Equal(t, "resumen", explanation.SummaryFor("src/a.rs"))
	assert.Empty(t, explanation.SummaryFor("other.rs"))
}
