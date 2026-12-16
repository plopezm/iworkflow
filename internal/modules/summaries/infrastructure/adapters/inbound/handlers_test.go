package inbound_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/modules/summaries/application"
	sumerrors "iworkflow/internal/modules/summaries/domain/errors"
	"iworkflow/internal/modules/summaries/domain/models"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
	"iworkflow/internal/modules/summaries/infrastructure/adapters/inbound"
)

type fakeCandidates struct {
	got   models.Range
	found application.Candidates
}

func (f *fakeCandidates) Execute(_ context.Context, rng models.Range) (application.Candidates, error) {
	f.got = rng
	return f.found, nil
}

type fakeJobs struct {
	started []models.Range
	startEr error
	snap    application.JobSnapshot
}

func (f *fakeJobs) Start(rng models.Range) error {
	f.started = append(f.started, rng)
	return f.startEr
}
func (f *fakeJobs) Snapshot() application.JobSnapshot { return f.snap }

type fakeFiles struct {
	list []outbound.StoredSummary
	md   map[string]string
	err  error
}

func (f *fakeFiles) Execute(context.Context) ([]outbound.StoredSummary, error) { return f.list, f.err }

type fakeRead struct{ files *fakeFiles }

func (f fakeRead) Execute(_ context.Context, name string) (string, error) {
	if f.files.err != nil {
		return "", f.files.err
	}
	data, ok := f.files.md[name]
	if !ok {
		return "", fs.ErrNotExist
	}
	return data, nil
}

type fakePDF struct{ files *fakeFiles }

func (f fakePDF) Execute(_ context.Context, name string) ([]byte, error) {
	if f.files.err != nil {
		return nil, f.files.err
	}
	if _, ok := f.files.md[name]; !ok {
		return nil, fs.ErrNotExist
	}
	return []byte("%PDF-fake"), nil
}

type fixture struct {
	router     http.Handler
	candidates *fakeCandidates
	jobs       *fakeJobs
	files      *fakeFiles
	setting    *fakeSwitch
	notes      *fakeNotes
}

func newFixture() *fixture {
	files := &fakeFiles{md: map[string]string{"summary-a.md": "# A"}, list: []outbound.StoredSummary{{Name: "summary-a.md", CreatedAt: time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC), Size: 12}}}
	fx := &fixture{candidates: &fakeCandidates{}, jobs: &fakeJobs{snap: application.JobSnapshot{State: application.JobIdle}}, files: files, setting: &fakeSwitch{enabled: true}, notes: &fakeNotes{}}
	now := func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }
	handlers := inbound.NewHandlers(inbound.Deps{Candidates: fx.candidates, Jobs: fx.jobs, List: files, Read: fakeRead{files}, PDF: fakePDF{files}, GetSetting: switchReader{fx.setting}, SetSetting: switchWriter{fx.setting}, Notes: fx.notes, Now: now})
	router := chi.NewRouter()
	handlers.Mount(router)
	fx.router = router
	return fx
}

func (fx *fixture) do(method string, target string, form url.Values) *httptest.ResponseRecorder {
	var req *http.Request
	if form != nil {
		req = httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		req = httptest.NewRequest(method, target, nil)
	}
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	fx.router.ServeHTTP(rec, req)
	return rec
}

func TestCandidatesListsBothSectionsForTheRange(t *testing.T) {
	fx := newFixture()
	fx.candidates.found = application.Candidates{
		Done:       []outbound.TaskInfo{{ID: "a", Title: "Add login", Status: "merged", UpdatedAt: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}},
		InProgress: []outbound.TaskInfo{{ID: "b", Title: "Refactor", Status: "running", UpdatedAt: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}},
	}

	rec := fx.do(http.MethodGet, "/summaries/candidates?from=2026-12-01&to=2026-12-07", nil)

	assert.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `data-summaries-section="done"`)
	assert.Contains(t, body, `data-summaries-section="in-progress"`)
	assert.Contains(t, body, "Add login")
	assert.Contains(t, body, "Refactor")
	assert.Equal(t, "2026-12-01", fx.candidates.got.From().Format("2006-01-02"))
	assert.Equal(t, "2026-12-07", fx.candidates.got.To().Format("2006-01-02"))
}

func TestCandidatesRejectsABadRangeWithoutQueryingTasks(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  string
	}{
		{"malformed date", "from=nope&to=2026-12-07", "valid start and end date"},
		{"missing date", "from=2026-12-01", "valid start and end date"},
		{"reversed range", "from=2026-12-07&to=2026-12-01", "must not be before"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture()

			rec := fx.do(http.MethodGet, "/summaries/candidates?"+tc.query, nil)

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), tc.want)
			assert.NotContains(t, rec.Body.String(), "data-summaries-section")
			assert.Zero(t, fx.candidates.got)
		})
	}
}

func TestGenerateStartsTheJobAndShowsTheProgressPanel(t *testing.T) {
	fx := newFixture()
	fx.jobs.snap = application.JobSnapshot{State: application.JobRunning, Done: 1, Total: 3}

	rec := fx.do(http.MethodPost, "/summaries/generate", url.Values{"from": {"2026-12-01"}, "to": {"2026-12-07"}})

	assert.Equal(t, http.StatusOK, rec.Code)
	require.Len(t, fx.jobs.started, 1)
	assert.Equal(t, "2026-12-07", fx.jobs.started[0].To().Format("2006-01-02"))
	body := rec.Body.String()
	assert.Contains(t, body, "1/3")
	assert.Contains(t, body, `hx-swap="morph:outerHTML"`)
	assert.Contains(t, body, "/summaries/job?prev=running")
}

func TestGenerateWithABadRangeStartsNothing(t *testing.T) {
	fx := newFixture()

	rec := fx.do(http.MethodPost, "/summaries/generate", url.Values{"from": {"2026-12-07"}, "to": {"2026-12-01"}})

	assert.Contains(t, rec.Body.String(), "must not be before")
	assert.Empty(t, fx.jobs.started)
}

func TestGenerateWhileRunningShowsTheRunningJobInsteadOfFailing(t *testing.T) {
	fx := newFixture()
	fx.jobs.startEr = application.ErrJobRunning
	fx.jobs.snap = application.JobSnapshot{State: application.JobRunning, Done: 0, Total: 2}

	rec := fx.do(http.MethodPost, "/summaries/generate", url.Values{"from": {"2026-12-01"}, "to": {"2026-12-07"}})

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "0/2")
}

func TestJobRaisesTheFilesEventOnlyWhenARunningJobEnds(t *testing.T) {
	tests := []struct {
		name        string
		prev        string
		state       application.JobState
		wantTrigger bool
		wantText    string
	}{
		{"running to done", "running", application.JobDone, true, "summary-x.md"},
		{"running to failed", "running", application.JobFailed, true, "boom"},
		{"done stays done", "done", application.JobDone, false, "summary-x.md"},
		{"still running", "running", application.JobRunning, false, "1/2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture()
			fx.jobs.snap = application.JobSnapshot{State: tc.state, Done: 1, Total: 2, Name: "summary-x.md", Error: "boom"}

			rec := fx.do(http.MethodGet, "/summaries/job?prev="+tc.prev, nil)

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), tc.wantText)
			if tc.wantTrigger {
				assert.Equal(t, "summaries-changed", rec.Header().Get("HX-Trigger"))
			} else {
				assert.Empty(t, rec.Header().Get("HX-Trigger"))
			}
		})
	}
}

func TestFilesListShowsEachSummaryWithItsActions(t *testing.T) {
	fx := newFixture()

	rec := fx.do(http.MethodGet, "/summaries/files", nil)

	body := rec.Body.String()
	assert.Contains(t, body, "summary-a.md")
	assert.Contains(t, body, `hx-get="/summaries/files/summary-a.md/viewer"`)
	assert.Contains(t, body, "/summaries/files/summary-a.md/pdf?download=1")
	assert.Contains(t, body, "/summaries/files/summary-a.md/md")
}

func TestViewerEmbedsThePDF(t *testing.T) {
	rec := newFixture().do(http.MethodGet, "/summaries/files/summary-a.md/viewer", nil)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `src="/summaries/files/summary-a.md/pdf"`)
}

func TestPDFIsServedInlineOrAsADownload(t *testing.T) {
	fx := newFixture()

	inline := fx.do(http.MethodGet, "/summaries/files/summary-a.md/pdf", nil)
	assert.Equal(t, http.StatusOK, inline.Code)
	assert.Equal(t, "application/pdf", inline.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", inline.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, `inline; filename=summary-a.pdf`, inline.Header().Get("Content-Disposition"))
	assert.Equal(t, "%PDF-fake", inline.Body.String())

	download := fx.do(http.MethodGet, "/summaries/files/summary-a.md/pdf?download=1", nil)
	assert.Equal(t, `attachment; filename=summary-a.pdf`, download.Header().Get("Content-Disposition"))
}

func TestMarkdownIsServedAsADownload(t *testing.T) {
	rec := newFixture().do(http.MethodGet, "/summaries/files/summary-a.md/md", nil)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "text/markdown; charset=utf-8", rec.Header().Get("Content-Type"))
	assert.Equal(t, `attachment; filename=summary-a.md`, rec.Header().Get("Content-Disposition"))
	assert.Equal(t, "# A", rec.Body.String())
}

func TestFileRoutesAnswer404ForMissingOrInvalidNames(t *testing.T) {
	for _, path := range []string{"pdf", "md", "viewer"} {
		t.Run("missing "+path, func(t *testing.T) {
			rec := newFixture().do(http.MethodGet, "/summaries/files/summary-zzz.md/"+path, nil)
			assert.Equal(t, http.StatusNotFound, rec.Code)
		})
	}
	fx := newFixture()
	fx.files.err = sumerrors.ErrInvalidName
	assert.Equal(t, http.StatusNotFound, fx.do(http.MethodGet, "/summaries/files/..%2Fsecret.md/md", nil).Code)
}

func TestFileRoutesAnswer500ForUnexpectedFailures(t *testing.T) {
	fx := newFixture()
	fx.files.err = errors.New("disk exploded")

	rec := fx.do(http.MethodGet, "/summaries/files/summary-a.md/pdf", nil)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "disk exploded", "internal errors are not leaked")
}

func TestTabStartsWithTheCurrentWorkWeek(t *testing.T) {
	handlers := newFixtureHandlers()

	var out strings.Builder
	require.NoError(t, handlers.Tab(context.Background()).Render(context.Background(), &out))

	body := out.String()
	assert.Contains(t, body, `value="2026-12-14"`)
	assert.Contains(t, body, `value="2026-12-18"`)
	assert.Contains(t, body, `hx-post="/summaries/generate"`)
}

func newFixtureHandlers() *inbound.Handlers {
	files := &fakeFiles{}
	now := func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }
	setting := &fakeSwitch{enabled: true}
	return inbound.NewHandlers(inbound.Deps{Candidates: &fakeCandidates{}, Jobs: &fakeJobs{}, List: files, Read: fakeRead{files}, PDF: fakePDF{files}, GetSetting: switchReader{setting}, SetSetting: switchWriter{setting}, Now: now})
}

// fakeSwitch is the stored switch of the summary block. readErr and writeErr make the store fail.
type fakeSwitch struct {
	enabled  bool
	readErr  error
	writeErr error
	writes   []bool
}

type switchReader struct{ sw *fakeSwitch }

func (r switchReader) Execute(context.Context) (bool, error) {
	return r.sw.enabled, r.sw.readErr
}

type switchWriter struct{ sw *fakeSwitch }

func (w switchWriter) Execute(_ context.Context, enabled bool) error {
	if w.sw.writeErr != nil {
		return w.sw.writeErr
	}
	w.sw.enabled = enabled
	w.sw.writes = append(w.sw.writes, enabled)
	return nil
}

// switchChecked tells whether the checkbox of the switch in the body is checked.
func switchChecked(t *testing.T, body string) bool {
	t.Helper()
	start := strings.Index(body, `name="enabled"`)
	require.GreaterOrEqual(t, start, 0, "the switch is missing")
	tag := body[start:]
	return strings.Contains(tag[:strings.Index(tag, ">")], " checked")
}

func TestTabShowsTheStoredSwitch(t *testing.T) {
	setting := &fakeSwitch{enabled: false}
	assert.False(t, switchChecked(t, newFixtureTab(t, setting)))

	setting.enabled = true
	assert.True(t, switchChecked(t, newFixtureTab(t, setting)))
}

// newFixtureTab renders the screen with the given stored switch.
func newFixtureTab(t *testing.T, setting *fakeSwitch) string {
	t.Helper()
	now := func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }
	handlers := inbound.NewHandlers(inbound.Deps{Candidates: &fakeCandidates{}, Jobs: &fakeJobs{}, List: &fakeFiles{}, Read: fakeRead{&fakeFiles{}}, PDF: fakePDF{&fakeFiles{}}, GetSetting: switchReader{setting}, SetSetting: switchWriter{setting}, Now: now})
	var out strings.Builder
	require.NoError(t, handlers.Tab(context.Background()).Render(context.Background(), &out))
	return out.String()
}

func TestSwitchPostStoresTheCheckboxAndAnswersTheCard(t *testing.T) {
	tests := map[string]struct {
		form url.Values
		want bool
	}{
		"checked":   {form: url.Values{"enabled": {"true"}}, want: true},
		"unchecked": {form: url.Values{}, want: false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			fx := newFixture()
			fx.setting.enabled = !tc.want

			rec := fx.do(http.MethodPost, "/summaries/settings", tc.form)

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, []bool{tc.want}, fx.setting.writes)
			assert.Equal(t, tc.want, switchChecked(t, rec.Body.String()), "the card shows the stored value")
			assert.Contains(t, rec.Body.String(), `id="summaries-capture-setting"`)
			assert.Contains(t, rec.Body.String(), `hx-post="/summaries/settings"`)
		})
	}
}

// A failed save is shown with a generic message and the card still shows the stored value; the error text stays
// in the log.
func TestSwitchPostShowsAGenericMessageWhenTheSaveFails(t *testing.T) {
	fx := newFixture()
	fx.setting.enabled = true
	fx.setting.writeErr = errors.New("disk exploded")

	rec := fx.do(http.MethodPost, "/summaries/settings", url.Values{})

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "The setting could not be saved.")
	assert.NotContains(t, rec.Body.String(), "disk exploded")
	assert.True(t, switchChecked(t, rec.Body.String()), "the stored value is still on")
}

// A switch that cannot be read is shown as off with the read failure, never as a guess.
func TestTabShowsAReadFailureAsOff(t *testing.T) {
	setting := &fakeSwitch{enabled: true, readErr: errors.New("database is locked")}
	now := func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }
	handlers := inbound.NewHandlers(inbound.Deps{Candidates: &fakeCandidates{}, Jobs: &fakeJobs{}, List: &fakeFiles{}, Read: fakeRead{&fakeFiles{}}, PDF: fakePDF{&fakeFiles{}}, GetSetting: switchReader{setting}, SetSetting: switchWriter{setting}, Now: now})
	var out strings.Builder
	require.NoError(t, handlers.Tab(context.Background()).Render(context.Background(), &out))

	assert.False(t, switchChecked(t, out.String()))
	assert.Contains(t, out.String(), "The setting could not be read.")
	assert.NotContains(t, out.String(), "database is locked")
}

// fakeNotes serves one task's notes, or the error it was built with.
type fakeNotes struct {
	notes application.TaskNotes
	err   error
	asked []string
}

func (f *fakeNotes) Execute(_ context.Context, taskID string) (application.TaskNotes, error) {
	f.asked = append(f.asked, taskID)
	return f.notes, f.err
}

const notesTaskID = "3f1c0a52-8d7e-4c1b-9a10-0b2f6d4e7a11"

func notesTask(prompt string) outbound.TaskInfo {
	return outbound.TaskInfo{
		ID:        notesTaskID,
		Title:     "Add login",
		Prompt:    prompt,
		Status:    "merged",
		UpdatedAt: time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC),
	}
}

// The notes tab lists the saved bullets; their text is escaped, never rendered as markup.
func TestNotesTabListsTheSavedBulletsEscaped(t *testing.T) {
	fx := newFixture()
	fx.notes.notes = application.TaskNotes{Task: notesTask("ignored"), Points: "- Adds <b>login</b>\n- Wires the session"}

	rec := fx.do(http.MethodGet, "/summaries/notes/"+notesTaskID, nil)

	assert.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Equal(t, []string{notesTaskID}, fx.notes.asked)
	assert.Contains(t, body, "Add login")
	assert.Contains(t, body, "merged · 2026-12-15 10:30")
	assert.Contains(t, body, "<li data-summaries-note>Adds &lt;b&gt;login&lt;/b&gt;</li>")
	assert.Contains(t, body, "<li data-summaries-note>Wires the session</li>")
	assert.NotContains(t, body, "<b>login</b>", "the notes are plain text")
	assert.NotContains(t, body, "data-summaries-notes-empty")
}

// Without saved notes the tab says when notes are saved and shows the request, truncated.
func TestNotesTabWithoutNotesShowsTheEmptyStateAndTheTruncatedRequest(t *testing.T) {
	fx := newFixture()
	fx.notes.notes = application.TaskNotes{Task: notesTask(strings.Repeat("a", 2000))}

	rec := fx.do(http.MethodGet, "/summaries/notes/"+notesTaskID, nil)

	body := rec.Body.String()
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, body, "data-summaries-notes-empty")
	assert.Contains(t, body, "No notes are saved for this task.")
	assert.Contains(t, body, "the summary block switch is on")
	assert.Contains(t, body, strings.Repeat("a", 1200)+"…")
	assert.NotContains(t, body, strings.Repeat("a", 1201), "the request is truncated")
	assert.NotContains(t, body, "data-summaries-notes-list")
}

func TestNotesTabOfAnUnknownTaskSaysItDoesNotExist(t *testing.T) {
	fx := newFixture()
	fx.notes.err = fmt.Errorf("task x: %w", application.ErrTaskNotFound)

	rec := fx.do(http.MethodGet, "/summaries/notes/"+notesTaskID, nil)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "The task does not exist.")
	assert.NotContains(t, rec.Body.String(), "data-summaries-note>")
}

func TestNotesTabShowsAGenericMessageWhenTheLoadFails(t *testing.T) {
	fx := newFixture()
	fx.notes.err = errors.New("database is locked")

	rec := fx.do(http.MethodGet, "/summaries/notes/"+notesTaskID, nil)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Something went wrong.")
	assert.NotContains(t, rec.Body.String(), "database is locked")
}

// Each task row of the preview is a link that opens its notes tab, and keeps the row marker.
func TestPreviewRowsAreLinksToTheNotesTab(t *testing.T) {
	fx := newFixture()
	fx.candidates.found = application.Candidates{Done: []outbound.TaskInfo{notesTask("p")}}

	rec := fx.do(http.MethodGet, "/summaries/candidates?from=2026-12-14&to=2026-12-18", nil)

	body := rec.Body.String()
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, body, "data-summaries-task")
	assert.Contains(t, body, `href="/summaries/notes/`+notesTaskID+`"`)
	assert.Contains(t, body, "data-dock-link")
	assert.Contains(t, body, `data-dock-path="/summaries/notes/`+notesTaskID+`"`)
	assert.Contains(t, body, `data-dock-title="Add login"`)
}
