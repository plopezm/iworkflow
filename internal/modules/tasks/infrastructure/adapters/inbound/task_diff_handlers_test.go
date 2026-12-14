package inbound

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/i18n"
	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

const diffTestPatch = "diff --git a/src/a.rs b/src/a.rs\n--- a/src/a.rs\n+++ b/src/a.rs\n@@ -1 +1 @@\n-a\n+b\n"

// diffTaskFake answers the task the tab reads for its title and its existence.
type diffTaskFake struct {
	task models.Task
	err  error
}

func (f *diffTaskFake) Execute(_ context.Context, _ models.TaskID) (models.Task, error) {
	return f.task, f.err
}

// diffReaderFake answers the diff and counts the reads. repos are the repositories of the task; projects records the
// project each diff was asked for.
type diffReaderFake struct {
	diff     models.TaskDiff
	err      error
	calls    int
	repos    []application.TaskRepo
	reposErr error
	projects []string
	// reposCalls counts the reads of the repositories.
	reposCalls int
}

func (f *diffReaderFake) Execute(ctx context.Context, id models.TaskID) (models.TaskDiff, error) {
	return f.ExecuteFor(ctx, id, "")
}

func (f *diffReaderFake) ExecuteFor(_ context.Context, _ models.TaskID, project string) (models.TaskDiff, error) {
	f.calls++
	f.projects = append(f.projects, project)
	return f.diff, f.err
}

func (f *diffReaderFake) Repos(_ context.Context, _ models.TaskID) ([]application.TaskRepo, error) {
	f.reposCalls++
	return f.repos, f.reposErr
}

// newDiffTaskForTest is a task with a known title and a fresh identifier.
func newDiffTaskForTest(t *testing.T) models.Task {
	t.Helper()
	id, err := models.NewTaskID()
	require.NoError(t, err)
	return models.Task{ID: id, Title: "Fix login", WorktreePath: "/wt/" + id.String()}
}

// newDiffHandlersForTest serves a task with one repository: its own worktree, as a single-project task has.
func newDiffHandlersForTest(get *diffTaskFake, diff *diffReaderFake) *DiffHandlers {
	if diff.repos == nil {
		diff.repos = []application.TaskRepo{{WorkspaceID: get.task.WorkspaceID, WorktreePath: get.task.WorktreePath, BaseBranch: get.task.BaseBranch}}
	}
	return NewDiffHandlers(DiffUseCases{Get: get, Diff: diff, Explain: &explainFake{}})
}

// explainFake is the explanation job as the report reads it: it records the starts and the cancels, and answers the
// snapshot that the test sets. has tells whether the job of the task is known.
type explainFake struct {
	starts    []application.ExplainDiffInput
	cancelled []models.TaskID
	has       bool
	snapshot  models.DiffExplanation
}

func (f *explainFake) Start(input application.ExplainDiffInput) {
	f.starts = append(f.starts, input)
	f.has = true
}

func (f *explainFake) Snapshot(_ models.TaskID) (models.DiffExplanation, bool) {
	return f.snapshot, f.has
}

func (f *explainFake) Cancel(id models.TaskID) {
	f.cancelled = append(f.cancelled, id)
	f.has = false
}

// inLanguage is a request context in one language, as the shell sets it.
func inLanguage(locale i18n.Locale) context.Context {
	return i18n.WithState(context.Background(), i18n.State{Locale: locale, Chosen: true})
}

func renderDiffTab(t *testing.T, h *DiffHandlers, locale i18n.Locale, rawID string) string {
	t.Helper()
	ctx := inLanguage(locale)
	routes := h.Tabs()
	require.Len(t, routes, 2)
	var out strings.Builder
	require.NoError(t, routes[0].Render(ctx, dock.Params{"id": rawID}).Render(ctx, &out))
	return out.String()
}

// diffViewRequest asks the view of a task for a query, as htmx does from a control of the view.
func diffViewRequest(t *testing.T, h *DiffHandlers, locale i18n.Locale, rawID string, query string) (int, string) {
	t.Helper()
	router := chi.NewRouter()
	h.Mount(router)
	request := httptest.NewRequest(http.MethodGet, "/tasks/"+rawID+"/diff/view?"+query, nil)
	request.Header.Set("HX-Request", "true")
	request = request.WithContext(inLanguage(locale))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder.Code, recorder.Body.String()
}

// diffReportRequest asks a printable report action of the task, as htmx does from a control of the report.
func diffReportRequest(t *testing.T, h *DiffHandlers, locale i18n.Locale, rawID string, query string) (int, string) {
	t.Helper()
	router := chi.NewRouter()
	h.Mount(router)
	request := httptest.NewRequest(http.MethodGet, "/tasks/"+rawID+"/diff/report?"+query, nil)
	request.Header.Set("HX-Request", "true")
	request = request.WithContext(inLanguage(locale))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder.Code, recorder.Body.String()
}

func TestDiffTabIsTheDockRouteOfTheTaskDiff(t *testing.T) {
	t.Parallel()
	h := newDiffHandlersForTest(&diffTaskFake{}, &diffReaderFake{})

	routes := h.Tabs()

	require.Len(t, routes, 2)
	assert.Equal(t, TaskDiffRouteName, routes[0].Name)
	assert.Equal(t, "/tasks/{id}/diff", routes[0].Pattern)
	assert.Equal(t, "±", routes[0].Icon)
}

func TestDiffTabTitleNamesTheTask(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, &diffReaderFake{})
	route := h.Tabs()[0]

	title := route.Title(inLanguage(i18n.En), dock.Params{"id": task.ID.String()})

	assert.Equal(t, "Diff · Fix login", title)
}

func TestDiffTabTitleFallsBackWhenTheTaskIsUnknown(t *testing.T) {
	t.Parallel()
	h := newDiffHandlersForTest(&diffTaskFake{err: werrors.NotFound("x")}, &diffReaderFake{})

	title := h.Tabs()[0].Title(inLanguage(i18n.En), dock.Params{"id": newDiffTaskForTest(t).ID.String()})

	assert.Equal(t, "Diff", title)
}

func TestDiffTabShowsTheDiffOfTheTask(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	reader := singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch, Commits: []string{"abc1234 fix"}})
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, reader)

	body := renderDiffTab(t, h, i18n.En, task.ID.String())

	assert.Contains(t, body, "src/a.rs")
	assert.Contains(t, body, ">Split<")
	assert.Contains(t, body, `id="diff-view-`)
	assert.Equal(t, 1, reader.calls)
}

func TestDiffTabSaysSoForATaskThatNoLongerExists(t *testing.T) {
	t.Parallel()
	h := newDiffHandlersForTest(&diffTaskFake{err: werrors.NotFound("x")}, &diffReaderFake{})

	body := renderDiffTab(t, h, i18n.En, newDiffTaskForTest(t).ID.String())

	assert.Contains(t, body, "This task no longer exists.")
}

func TestDiffTabRejectsAnInvalidIdentifierInTheRequestLanguage(t *testing.T) {
	t.Parallel()
	get := &diffTaskFake{}
	h := newDiffHandlersForTest(get, &diffReaderFake{})

	body := renderDiffTab(t, h, i18n.Es, "nope")

	assert.Contains(t, body, msgInvalidTask.Es)
	assert.NotContains(t, body, "no válido: nope")
}

func TestDiffTabSaysThatTheDiffCannotBeReadWithoutTheInternalText(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, &diffReaderFake{err: errors.New("git exploded")})

	body := renderDiffTab(t, h, i18n.Fr, task.ID.String())

	assert.Contains(t, body, msgDiffUnavailable.Fr)
	assert.NotContains(t, body, "git exploded")
}

func TestDiffViewAnswersTheLayoutItWasAsked(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}))

	code, body := diffViewRequest(t, h, i18n.En, task.ID.String(), "view=unified&scope=ab12")

	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `id="diff-view-ab12"`)
	assert.Contains(t, body, `class="diff-sign"`)
	assert.Regexp(t, `diff-segment-active" aria-pressed="true"[^>]*>Unified</button>`, body)
}

func TestDiffViewWithoutTheTreeHasNoSidebar(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}))

	_, body := diffViewRequest(t, h, i18n.En, task.ID.String(), "tree=0")

	assert.NotContains(t, body, `class="diff-sidebar"`)
	assert.Contains(t, body, `class="diff-cards"`)
}

func TestDiffViewDropsAScopeThatIsNotAPageInstance(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}))

	_, body := diffViewRequest(t, h, i18n.En, task.ID.String(), "scope=BAD!")

	assert.Contains(t, body, `id="diff-view"`)
	assert.NotContains(t, body, "BAD!")
}

func TestDiffViewSaysThatTheDiffCannotBeReadInTheRequestLanguage(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, &diffReaderFake{err: errors.New("boom")})

	code, body := diffViewRequest(t, h, i18n.Es, task.ID.String(), "")

	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, msgDiffUnavailable.Es)
	assert.NotContains(t, body, "boom")
}

// A view that cannot read the diff answers the region with its controls still in it, so the layout can be changed again
// and the rest of the page is not lost.
func TestDiffViewKeepsTheControlsWhenTheDiffCannotBeRead(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, &diffReaderFake{err: errors.New("git exploded")})

	code, body := diffViewRequest(t, h, i18n.En, task.ID.String(), "scope=ab12&view=unified")

	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `id="diff-view-ab12"`)
	assert.Contains(t, body, `class="diff-toolbar"`)
	assert.Contains(t, body, msgDiffUnavailable.En)
	assert.NotContains(t, body, "git exploded")
}

// A task that no longer exists keeps the region too, so the view that asked is still the one that answers.
func TestDiffViewSaysSoForATaskThatNoLongerExistsInItsRegion(t *testing.T) {
	t.Parallel()
	h := newDiffHandlersForTest(&diffTaskFake{err: werrors.NotFound("x")}, &diffReaderFake{})

	code, body := diffViewRequest(t, h, i18n.En, newDiffTaskForTest(t).ID.String(), "scope=ab12")

	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `id="diff-view-ab12"`)
	assert.Contains(t, body, "This task no longer exists.")
}

// The read error goes to the log with the task it belongs to, so the failure can be followed to its task. The default
// logger is swapped, so this test does not run in parallel.
func TestDiffViewLogsTheTaskWhoseDiffCouldNotBeRead(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	task := newDiffTaskForTest(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, &diffReaderFake{err: errors.New("git exploded")})

	diffViewRequest(t, h, i18n.En, task.ID.String(), "")

	assert.Contains(t, logs.String(), "task="+task.ID.String())
	assert.Contains(t, logs.String(), "git exploded")
}

// The plain report renders the printable content of the diff: the toolbar of the report, the commits, the summary
// and the patch grouped per file, each line with its class.
func TestDiffReportRendersThePlainReport(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, &diffReaderFake{diff: models.TaskDiff{Patch: diffTestPatch, Commits: []string{"abc1234 fix"}}})

	code, body := diffReportRequest(t, h, i18n.En, task.ID.String(), "action=plain")

	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `class="print-report"`)
	assert.Contains(t, body, `class="print-report-toolbar"`)
	assert.Contains(t, body, `class="print-report-page"`)
	assert.Contains(t, body, task.Title)
	assert.Contains(t, body, `class="print-report-block"`)
	assert.Contains(t, body, `class="diff-add"`)
	assert.Contains(t, body, `class="diff-del"`)
}

// The explained report starts the explanation job of the task and answers the report that waits for its first
// progress: the report renders behind the progress dialog until the overview is there.
func TestDiffReportExplainedStartsTheJobAndWaits(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	explain := &explainFake{}
	h := NewDiffHandlers(DiffUseCases{Get: &diffTaskFake{task: task}, Diff: singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}), Explain: explain})

	code, body := diffReportRequest(t, h, i18n.En, task.ID.String(), "action=explained")

	assert.Equal(t, http.StatusOK, code)
	require.Len(t, explain.starts, 1)
	assert.Equal(t, task.ID, explain.starts[0].TaskID)
	assert.Equal(t, task.WorktreePath, explain.starts[0].Dir)
	assert.Equal(t, task.Title, explain.starts[0].Title)
	assert.Equal(t, "en", explain.starts[0].Language)
	assert.Equal(t, diffTestPatch, explain.starts[0].Diff.Patch)
	assert.Contains(t, body, "Generating PDF")
	assert.Contains(t, body, "action=poll")
	assert.NotContains(t, body, "since=")
}

// The explanation is written in the language of the request.
func TestDiffReportExplainedAsksForTheRequestLanguage(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	explain := &explainFake{}
	h := NewDiffHandlers(DiffUseCases{Get: &diffTaskFake{task: task}, Diff: singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}), Explain: explain})

	diffReportRequest(t, h, i18n.Es, task.ID.String(), "action=explained")

	require.Len(t, explain.starts, 1)
	assert.Equal(t, "es", explain.starts[0].Language)
}

// The poll shows the progress of the job: the overview and the bubbles that exist, with the count of files, and it
// keeps polling until the job is complete.
func TestDiffReportPollShowsTheProgressUntilTheJobIsComplete(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	explain := &explainFake{has: true, snapshot: models.DiffExplanation{
		Overview: "RESUMEN-GENERAL", FilesTotal: 3, FilesDone: 1,
		Files: map[string]models.FileExplanation{"src/a.rs": {Summary: "a", Hunks: map[int]string{1: "NOTA-UNO"}}},
	}}
	h := NewDiffHandlers(DiffUseCases{Get: &diffTaskFake{task: task}, Diff: singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}), Explain: explain})

	_, body := diffReportRequest(t, h, i18n.En, task.ID.String(), "action=poll")

	assert.Contains(t, body, `class="print-report"`)
	assert.Contains(t, body, "RESUMEN-GENERAL")
	assert.Contains(t, body, "NOTA-UNO")
	assert.Contains(t, body, "1 of 3 files")
	assert.Contains(t, body, "action=poll")
	assert.NotContains(t, body, "Generating PDF")
}

// Once the job is complete the poll answers the finished report, and nothing polls it any more.
func TestDiffReportPollRendersTheFinishedReport(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	explain := &explainFake{has: true, snapshot: models.DiffExplanation{
		Overview: "RESUMEN-GENERAL", FilesTotal: 1, FilesDone: 1, Done: true,
		Files: map[string]models.FileExplanation{"src/a.rs": {Summary: "a", Hunks: map[int]string{1: "NOTA-UNO"}}},
	}}
	h := NewDiffHandlers(DiffUseCases{Get: &diffTaskFake{task: task}, Diff: singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}), Explain: explain})

	code, body := diffReportRequest(t, h, i18n.En, task.ID.String(), "action=poll")

	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `class="print-report"`)
	assert.Contains(t, body, "NOTA-UNO")
	assert.NotContains(t, body, "action=poll")
}

// A job that ended without an overview is a failure the report says in the request language, without the text of
// the agent.
func TestDiffReportPollShowsAFailedJob(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	explain := &explainFake{has: true, snapshot: models.DiffExplanation{Failed: true}}
	h := NewDiffHandlers(DiffUseCases{Get: &diffTaskFake{task: task}, Diff: singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}), Explain: explain})

	_, body := diffReportRequest(t, h, i18n.Es, task.ID.String(), "action=poll")

	assert.Contains(t, body, msgExplanationFailed.Es)
	assert.Contains(t, body, "action=close")
	assert.NotContains(t, body, "action=poll")
}

// After a server restart the job is unknown: the report says so and offers a way out instead of waiting forever.
func TestDiffReportPollSaysWhenTheJobIsUnknown(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	h := NewDiffHandlers(DiffUseCases{Get: &diffTaskFake{task: task}, Diff: singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}), Explain: &explainFake{}})

	_, body := diffReportRequest(t, h, i18n.En, task.ID.String(), "action=poll")

	assert.Contains(t, body, msgExplanationUnavailable.En)
	assert.Contains(t, body, "action=close")
	assert.NotContains(t, body, "action=poll")
}

// A task without worktree has no files to explain: the report fails with that reason and no job starts.
func TestDiffReportExplainedFailsWithoutAWorktree(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	task.WorktreePath = ""
	explain := &explainFake{}
	h := NewDiffHandlers(DiffUseCases{Get: &diffTaskFake{task: task}, Diff: singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}), Explain: explain})

	_, body := diffReportRequest(t, h, i18n.En, task.ID.String(), "action=explained")

	assert.Empty(t, explain.starts)
	assert.Contains(t, body, msgExplanationNoWorktree.En)
	assert.Contains(t, body, "action=close")
	assert.NotContains(t, body, "action=poll")
}

// When the diff has no changes, explained does not start an explanation job.
func TestDiffReportExplainedWithNoChangesStartsNoJob(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	explain := &explainFake{}
	h := NewDiffHandlers(DiffUseCases{Get: &diffTaskFake{task: task}, Diff: singleRepoReader(task, models.TaskDiff{Patch: "", Commits: nil}), Explain: explain})

	code, body := diffReportRequest(t, h, i18n.En, task.ID.String(), "action=explained")

	assert.Equal(t, http.StatusOK, code)
	assert.Empty(t, explain.starts)
	assert.NotContains(t, body, "Generating PDF")
	assert.Contains(t, body, "No changes compared to the base branch.")
}

// The close of the report stops its job and answers the diff view again.
func TestDiffReportCloseCancelsTheJob(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	explain := &explainFake{has: true}
	h := NewDiffHandlers(DiffUseCases{Get: &diffTaskFake{task: task}, Diff: singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}), Explain: explain})

	code, body := diffReportRequest(t, h, i18n.En, task.ID.String(), "action=close")

	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, []models.TaskID{task.ID}, explain.cancelled)
	assert.NotContains(t, body, `class="print-report"`)
	assert.Contains(t, body, `class="diff-cards"`)
}

// Report actions preserve the diff layout across plain, close, and poll.
func TestDiffReportPreservesLayout(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	reader := singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch, Commits: []string{"abc1234 fix"}})
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, reader)

	_, bodyPlain := diffReportRequest(t, h, i18n.En, task.ID.String(), "action=plain&tree=1")
	assert.Contains(t, bodyPlain, "tree=1")

	_, bodyClose := diffReportRequest(t, h, i18n.En, task.ID.String(), "action=close&tree=1")
	assert.Contains(t, bodyClose, "tree=1")
	assert.Contains(t, bodyClose, `class="diff-sidebar"`)
}

// The close of the report stops the report and answers the diff view again: the summary and the file cards of
// the task diff come back, without the report content.
func TestDiffReportCloseStopsWaiting(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	reader := singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch, Commits: []string{"abc1234 fix"}})
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, reader)

	code, body := diffReportRequest(t, h, i18n.En, task.ID.String(), "action=close")

	assert.Equal(t, http.StatusOK, code)
	assert.NotContains(t, body, `class="print-report"`)
	assert.Contains(t, body, `class="diff-summary"`)
	assert.Contains(t, body, `class="diff-cards"`)
	assert.Contains(t, body, "src/a.rs")
	assert.Equal(t, 1, reader.calls)
}

// The report answers an action that is not one of the reports of the task.
func TestDiffReportRejectsAnUnknownAction(t *testing.T) {
	t.Parallel()
	h := newDiffHandlersForTest(&diffTaskFake{}, singleRepoReader(models.Task{}, models.TaskDiff{Patch: diffTestPatch}))

	code, body := diffReportRequest(t, h, i18n.En, newDiffTaskForTest(t).ID.String(), "action=nope")

	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, msgInvalidReportAction.En)
}

func TestDiffViewRejectsAnInvalidIdentifier(t *testing.T) {
	t.Parallel()
	reader := &diffReaderFake{}
	h := newDiffHandlersForTest(&diffTaskFake{}, reader)

	_, body := diffViewRequest(t, h, i18n.En, "nope", "")

	assert.Contains(t, body, msgInvalidTask.En)
	assert.Equal(t, 0, reader.calls)
}

// The files of a diff can be edited only while the task has its worktree, so the cards offer the editor then.
func TestDiffTabOffersTheEditorOnlyWhileTheTaskHasItsWorktree(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		status  models.TaskStatus
		offered bool
	}{
		{name: "running task keeps its worktree", status: models.StatusRunning, offered: true},
		{name: "merged task has no worktree", status: models.StatusMerged, offered: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			task := newDiffTaskForTest(t)
			task.Status = tc.status
			h := newDiffHandlersForTest(&diffTaskFake{task: task}, singleRepoReader(task, models.TaskDiff{Patch: diffTestPatch}))

			html := renderDiffTab(t, h, i18n.En, task.ID.String())

			assert.Equal(t, tc.offered, strings.Contains(html, `hx-get="/tasks/`+task.ID.String()+`/file?`))
		})
	}
}

// singleRepoReader answers the diff of a task that has one repository: its own worktree, with the base of the task.
func singleRepoReader(task models.Task, diff models.TaskDiff) *diffReaderFake {
	return &diffReaderFake{diff: diff, repos: []application.TaskRepo{{WorkspaceID: task.WorkspaceID, WorktreePath: task.WorktreePath, BaseBranch: task.BaseBranch}}}
}

func renderDiffFileTab(t *testing.T, h *DiffHandlers, rawID string, file string) string {
	t.Helper()
	ctx := inLanguage(i18n.En)
	routes := h.Tabs()
	require.Len(t, routes, 2)
	assert.Equal(t, TaskDiffFileRouteName, routes[1].Name)
	assert.Equal(t, "/tasks/{id}/diff/file/{path...}", routes[1].Pattern)
	var out strings.Builder
	require.NoError(t, routes[1].Render(ctx, dock.Params{"id": rawID, "path": file}).Render(ctx, &out))
	return out.String()
}

func TestDiffFileTabShowsOnlyTheCardOfThatFile(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	patch := diffTestPatch + "diff --git a/src/b.rs b/src/b.rs\n--- a/src/b.rs\n+++ b/src/b.rs\n@@ -1 +1 @@\n-x\n+y\n"
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, &diffReaderFake{diff: models.TaskDiff{Patch: patch}})

	body := renderDiffFileTab(t, h, task.ID.String(), "src/b.rs")

	assert.Contains(t, body, `class="diff-card"`)
	assert.Contains(t, body, "src/b.rs")
	assert.NotContains(t, body, "src/a.rs")
}

func TestDiffFileTabSaysWhenTheFileHasNoChanges(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, &diffReaderFake{diff: models.TaskDiff{Patch: diffTestPatch}})

	body := renderDiffFileTab(t, h, task.ID.String(), "src/none.rs")

	assert.Contains(t, body, "This file has no changes.")
	assert.NotContains(t, body, "diff-card")
}

func TestDiffFileTabOfAMultiProjectTaskResolvesTheRepositoryFromTheFolder(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)
	repos := []application.TaskRepo{
		{WorkspaceID: "ws-main", WorktreePath: "/wt/main-1111"},
		{WorkspaceID: "ws-api", WorktreePath: "/wt/api-2222"},
	}
	for _, tc := range []struct {
		name         string
		file         string
		wantProjects []string
		wantChanged  bool
	}{
		{name: "primary repository", file: "main-1111/src/a.rs", wantProjects: []string{""}, wantChanged: true},
		{name: "extra repository", file: "api-2222/src/a.rs", wantProjects: []string{"ws-api"}, wantChanged: true},
		{name: "file the repository does not change", file: "api-2222/src/none.rs", wantProjects: []string{"ws-api"}, wantChanged: false},
		{name: "unknown folder reads no diff", file: "web-3333/src/a.rs", wantProjects: nil, wantChanged: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reader := &diffReaderFake{diff: models.TaskDiff{Patch: diffTestPatch}, repos: repos}
			h := newDiffHandlersForTest(&diffTaskFake{task: task}, reader)

			body := renderDiffFileTab(t, h, task.ID.String(), tc.file)

			assert.Equal(t, tc.wantChanged, strings.Contains(body, `class="diff-card"`))
			assert.Equal(t, !tc.wantChanged, strings.Contains(body, "This file has no changes."))
			assert.Equal(t, tc.wantProjects, reader.projects)
		})
	}
}

func TestDiffFileTabReadsTheRepositoriesOnceAndAnswersTheirFailure(t *testing.T) {
	t.Parallel()
	task := newDiffTaskForTest(t)

	failing := &diffReaderFake{reposErr: errors.New("boom"), repos: []application.TaskRepo{{WorktreePath: task.WorktreePath}}}
	h := newDiffHandlersForTest(&diffTaskFake{task: task}, failing)
	body := renderDiffFileTab(t, h, task.ID.String(), "src/a.rs")
	assert.Contains(t, body, msgDiffUnavailable.En)
	assert.NotContains(t, body, "boom")
	assert.Zero(t, failing.calls)

	reader := &diffReaderFake{diff: models.TaskDiff{Patch: diffTestPatch}}
	h = newDiffHandlersForTest(&diffTaskFake{task: task}, reader)
	assert.Contains(t, renderDiffFileTab(t, h, task.ID.String(), "src/a.rs"), `class="diff-card"`)
	assert.Equal(t, 1, reader.reposCalls)
}

func TestDiffFileTabRejectsAnInvalidTaskAndSaysWhenTheTaskIsGone(t *testing.T) {
	t.Parallel()
	h := newDiffHandlersForTest(&diffTaskFake{}, &diffReaderFake{})
	assert.Contains(t, renderDiffFileTab(t, h, "nope", "a.rs"), msgInvalidTask.En)

	gone := newDiffHandlersForTest(&diffTaskFake{err: werrors.NotFound("x")}, &diffReaderFake{})
	assert.Contains(t, renderDiffFileTab(t, gone, newDiffTaskForTest(t).ID.String(), "a.rs"), "This task no longer exists.")
}
