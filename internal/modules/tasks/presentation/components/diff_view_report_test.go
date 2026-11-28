package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/tasks/presentation/components"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// Tests of the explanation bubbles of the printable report: a note sits above the hunk it explains, the report
// progresses while the job runs, and the polling refreshes the region with a morph.

const reportPatch = "diff --git a/src/a.rs b/src/a.rs\n--- a/src/a.rs\n+++ b/src/a.rs\n@@ -1 +1 @@\n-a\n+b\n@@ -5 +5 @@\n-c\n+d\n"

func reportViewWith(phase state.DiffReport) state.DiffView {
	view := viewOf("sc1", state.DefaultDiffLayout(), dto.TaskDiffDTO{Patch: reportPatch, Commits: []string{"c"}})
	view.Title = "Fix login"
	view.Report = phase
	return view
}

func explainedReport(explanation state.Explanation) state.DiffReport {
	return state.DiffReport{TaskID: "task-1", Request: state.ReportRequestExplained}.WithExplanation(explanation)
}

func oneNoteExplanation(complete bool, progress state.Explanation) state.Explanation {
	progress.Files = map[string]state.FileNotes{
		"src/a.rs": {Summary: "Cambia a", Hunks: map[int]string{2: "NOTA-SEGUNDO"}},
	}
	progress.Overview = "Resumen del cambio"
	progress.Complete = complete
	return progress
}

func TestABubbleSitsAboveTheHunkItExplains(t *testing.T) {
	t.Parallel()
	view := reportViewWith(explainedReport(oneNoteExplanation(true, state.Explanation{Total: 1, Done: 1})))

	html := renderIn(t, i18n.En, components.DiffView(view))

	require.Contains(t, html, "NOTA-SEGUNDO")
	bubble := strings.Index(html, "NOTA-SEGUNDO")
	assert.Less(t, strings.Index(html, "@@ -1 +1 @@"), bubble, "the first hunk has no note, so its header comes before the bubble of the second")
	assert.Less(t, bubble, strings.Index(html, "@@ -5 +5 @@"), "the bubble is above the second hunk")
	opening := strings.LastIndex(html[:bubble], `class="report-bubble"`)
	require.GreaterOrEqual(t, opening, 0, "the note is in a bubble")
	assert.NotContains(t, html[opening:bubble], "<pre", "the bubble is not inside the patch of the hunk above")
}

func TestHunksWithoutANoteRenderNoBubble(t *testing.T) {
	t.Parallel()
	view := reportViewWith(explainedReport(oneNoteExplanation(true, state.Explanation{Total: 1, Done: 1})))

	html := renderIn(t, i18n.En, components.DiffView(view))

	assert.Equal(t, 1, strings.Count(html, `class="report-bubble"`))
}

func TestTheOverviewOpensTheReportWithItsMarkdown(t *testing.T) {
	t.Parallel()
	view := reportViewWith(explainedReport(oneNoteExplanation(true, state.Explanation{Total: 1, Done: 1})))

	html := renderIn(t, i18n.En, components.DiffView(view))

	assert.Contains(t, html, "Overview")
	assert.Contains(t, html, "Resumen del cambio")
	assert.Contains(t, html, "Cambia a")
}

func TestTheProgressPhaseShowsTheReportWithItsCountAndPolls(t *testing.T) {
	t.Parallel()
	progress := oneNoteExplanation(false, state.Explanation{Total: 3, Done: 1})
	view := reportViewWith(explainedReport(progress))

	html := renderIn(t, i18n.En, components.DiffView(view))

	assert.Contains(t, html, `class="print-report"`)
	assert.Contains(t, html, `class="report-progress"`)
	assert.Contains(t, html, "1 of 3 files")
	assert.Contains(t, html, "NOTA-SEGUNDO")
	assert.NotContains(t, html, "Generating PDF", "the progress dialog is for the wait before the overview")
	assert.Contains(t, html, "action=poll")
	assert.Regexp(t, `hx-swap="morph:outerHTML"`, html)
	assert.Regexp(t, `hx-sync="this:replace"`, html)
}

func TestTheWaitingPhaseShowsTheProgressDialogAndPolls(t *testing.T) {
	t.Parallel()
	view := reportViewWith(explainedReport(state.Explanation{}))

	html := renderIn(t, i18n.En, components.DiffView(view))

	assert.Contains(t, html, "Generating PDF")
	assert.NotContains(t, html, `class="print-report"`)
	assert.Contains(t, html, "action=poll")
	assert.Regexp(t, `hx-swap="morph:outerHTML"`, html)
}

func TestTheReadyPhaseStopsPollingAndHasNoProgressBar(t *testing.T) {
	t.Parallel()
	view := reportViewWith(explainedReport(oneNoteExplanation(true, state.Explanation{Total: 1, Done: 1})))

	html := renderIn(t, i18n.En, components.DiffView(view))

	assert.Contains(t, html, `class="print-report"`)
	assert.NotContains(t, html, "action=poll")
	assert.NotContains(t, html, `class="report-progress"`)
}

func TestAFailedReportShowsItsFailureAndAWayOut(t *testing.T) {
	t.Parallel()
	view := reportViewWith(state.DiffReport{TaskID: "task-1", Request: state.ReportRequestExplained}.WithFailure("the explanation failed"))

	html := renderIn(t, i18n.En, components.DiffView(view))

	assert.Contains(t, html, "the explanation failed")
	assert.Contains(t, html, "action=close")
	assert.NotContains(t, html, "action=poll")
}

func TestTheReportSaysItIsPreparedInTheRequestLanguage(t *testing.T) {
	t.Parallel()
	view := reportViewWith(explainedReport(oneNoteExplanation(false, state.Explanation{Total: 4, Done: 2})))

	html := renderIn(t, i18n.Es, components.DiffView(view))

	assert.Contains(t, html, "2 de 4 ficheros")
}

func TestAReportWithFilesThatCouldNotBeExplainedSaysSo(t *testing.T) {
	t.Parallel()
	view := reportViewWith(explainedReport(oneNoteExplanation(true, state.Explanation{Total: 3, Done: 3, FilesFailed: 2})))

	html := renderIn(t, i18n.En, components.DiffView(view))

	assert.Contains(t, html, "2 files could not be explained")
	assert.Contains(t, html, `class="notice notice-warn`)
}

func TestAReportWithEveryFileExplainedHasNoFailureNotice(t *testing.T) {
	t.Parallel()
	view := reportViewWith(explainedReport(oneNoteExplanation(true, state.Explanation{Total: 1, Done: 1})))

	html := renderIn(t, i18n.En, components.DiffView(view))

	assert.NotContains(t, html, "could not be explained")
}
