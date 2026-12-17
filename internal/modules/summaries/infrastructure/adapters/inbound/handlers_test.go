package inbound_test

import (
	"context"
	"errors"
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
	// listErrAfterDelete makes the list fail once a file has been deleted.
	listErrAfterDelete error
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

type fakeDelete struct{ files *fakeFiles }

func (f fakeDelete) Execute(_ context.Context, name string) error {
	if _, ok := f.files.md[name]; !ok {
		return fs.ErrNotExist
	}
	delete(f.files.md, name)
	f.files.list = nil
	f.files.err = f.files.listErrAfterDelete
	return nil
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
	agent      *fakeAgentChoice
}

func newFixture() *fixture {
	files := &fakeFiles{md: map[string]string{"summary-a.md": "# A"}, list: []outbound.StoredSummary{{Name: "summary-a.md", CreatedAt: time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC), Size: 12}}}
	fx := &fixture{candidates: &fakeCandidates{}, jobs: &fakeJobs{snap: application.JobSnapshot{State: application.JobIdle}}, files: files, setting: &fakeSwitch{}, agent: &fakeAgentChoice{}}
	now := func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }
	handlers := inbound.NewHandlers(inbound.Deps{Candidates: fx.candidates, Jobs: fx.jobs, List: files, Read: fakeRead{files}, Delete: fakeDelete{files}, PDF: fakePDF{files}, GetSetting: switchReader{fx.setting}, SetSetting: switchWriter{fx.setting}, GetAgent: agentReader{fx.agent}, SetAgent: agentWriter{fx.agent}, Now: now})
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
	assert.Contains(t, body, `name="enabled"`, "the agent switch is on the screen")
	assert.False(t, switchChecked(t, body), "the agent is off by default")
}

func newFixtureHandlers() *inbound.Handlers {
	files := &fakeFiles{}
	now := func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) }
	setting := &fakeSwitch{}
	return inbound.NewHandlers(inbound.Deps{Candidates: &fakeCandidates{}, Jobs: &fakeJobs{}, List: files, Read: fakeRead{files}, Delete: fakeDelete{files}, PDF: fakePDF{files}, GetSetting: switchReader{setting}, SetSetting: switchWriter{setting}, GetAgent: agentReader{&fakeAgentChoice{}}, SetAgent: agentWriter{&fakeAgentChoice{}}, Now: now})
}

// fakeSwitch is the stored agent switch. readErr and writeErr make the store fail.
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
	handlers := inbound.NewHandlers(inbound.Deps{Candidates: &fakeCandidates{}, Jobs: &fakeJobs{}, List: &fakeFiles{}, Read: fakeRead{&fakeFiles{}}, Delete: fakeDelete{&fakeFiles{}}, PDF: fakePDF{&fakeFiles{}}, GetSetting: switchReader{setting}, SetSetting: switchWriter{setting}, GetAgent: agentReader{&fakeAgentChoice{}}, SetAgent: agentWriter{&fakeAgentChoice{}}, Now: now})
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
	handlers := inbound.NewHandlers(inbound.Deps{Candidates: &fakeCandidates{}, Jobs: &fakeJobs{}, List: &fakeFiles{}, Read: fakeRead{&fakeFiles{}}, Delete: fakeDelete{&fakeFiles{}}, PDF: fakePDF{&fakeFiles{}}, GetSetting: switchReader{setting}, SetSetting: switchWriter{setting}, GetAgent: agentReader{&fakeAgentChoice{}}, SetAgent: agentWriter{&fakeAgentChoice{}}, Now: now})
	var out strings.Builder
	require.NoError(t, handlers.Tab(context.Background()).Render(context.Background(), &out))

	assert.False(t, switchChecked(t, out.String()))
	assert.Contains(t, out.String(), "The setting could not be read.")
	assert.NotContains(t, out.String(), "database is locked")
}

// Each task row of the preview is plain text with the row marker: there is no notes tab to open to open.
func TestPreviewRowsShowTheTaskWithoutALink(t *testing.T) {
	fx := newFixture()
	fx.candidates.found = application.Candidates{Done: []outbound.TaskInfo{{ID: "t1", Title: "Add login", Status: "merged", UpdatedAt: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)}}}

	rec := fx.do(http.MethodGet, "/summaries/candidates?from=2026-12-14&to=2026-12-18", nil)

	body := rec.Body.String()
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, body, "data-summaries-task")
	assert.Contains(t, body, "Add login")
	assert.NotContains(t, body, "data-dock-link")
}

func TestFilesListOffersAConfirmedDeleteForEachSummary(t *testing.T) {
	body := newFixture().do(http.MethodGet, "/summaries/files", nil).Body.String()

	assert.Contains(t, body, `hx-delete="/summaries/files/summary-a.md"`)
	assert.Contains(t, body, `hx-confirm=`)
	assert.Contains(t, body, `hx-target="#summaries-files"`)
	assert.Contains(t, body, `hx-swap="morph:innerHTML"`)
}

func TestDeleteRemovesTheSummaryAndAnswersWithTheRefreshedList(t *testing.T) {
	fx := newFixture()

	rec := fx.do(http.MethodDelete, "/summaries/files/summary-a.md", nil)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "summary-a.md")
	assert.Contains(t, rec.Body.String(), "No summaries generated yet.")
	assert.Equal(t, http.StatusNotFound, fx.do(http.MethodGet, "/summaries/files/summary-a.md/md", nil).Code)
}

func TestDeleteOfAMissingSummaryIsNotFound(t *testing.T) {
	rec := newFixture().do(http.MethodDelete, "/summaries/files/summary-x.md", nil)

	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestDeleteSucceedsEvenWhenTheListCannotBeReadAfterwards(t *testing.T) {
	fx := newFixture()
	fx.files.listErrAfterDelete = errors.New("list down")

	rec := fx.do(http.MethodDelete, "/summaries/files/summary-a.md", nil)

	assert.Equal(t, http.StatusNoContent, rec.Code, "the file is gone, so the delete itself succeeded")
	assert.Equal(t, "summaries-changed", rec.Header().Get("HX-Trigger"), "the page reloads the list on its own")
	assert.NotContains(t, rec.Body.String(), "summary-a.md")
}

// fakeAgentChoice is the stored agent. runtimes and models are what the catalog offers; writeErr makes the store fail.
type fakeAgentChoice struct {
	choice   outbound.AgentChoice
	runtimes []string
	models   []string
	levels   []string
	writeErr error
	writes   []outbound.AgentChoice
}

type agentReader struct{ agent *fakeAgentChoice }

func (r agentReader) Execute(context.Context) (application.AgentOptions, error) {
	return application.AgentOptions{Choice: r.agent.choice, Runtimes: r.agent.runtimes, Models: r.agent.models, Thinking: r.agent.levels}, nil
}

type agentWriter struct{ agent *fakeAgentChoice }

func (w agentWriter) Execute(_ context.Context, choice outbound.AgentChoice) error {
	if w.agent.writeErr != nil {
		return w.agent.writeErr
	}
	w.agent.choice = choice
	w.agent.writes = append(w.agent.writes, choice)
	return nil
}

// With the switch on, the card offers the agents and the models of the chosen one, and selects the stored choice.
func TestCardOffersTheAgentAndModelWhenTheSwitchIsOn(t *testing.T) {
	fx := newFixture()
	fx.setting.enabled = true
	fx.agent.runtimes = []string{"pi", "claude"}
	fx.agent.models = []string{"anthropic/haiku", "anthropic/opus"}
	fx.agent.choice = outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku"}

	rec := fx.do(http.MethodPost, "/summaries/settings", url.Values{"enabled": {"true"}, "runtime": {"pi"}, "model": {"anthropic/haiku"}})

	body := rec.Body.String()
	assert.Contains(t, body, `name="runtime"`)
	assert.Contains(t, body, `name="model"`)
	assert.Contains(t, body, `<option value="claude">claude</option>`)
	assert.Contains(t, body, `<option value="anthropic/haiku" selected>anthropic/haiku</option>`)
	assert.Contains(t, body, `<option value="anthropic/opus">anthropic/opus</option>`)
}

// With the switch off no selector is shown, since no agent runs.
func TestCardHidesTheSelectorsWhenTheSwitchIsOff(t *testing.T) {
	fx := newFixture()
	fx.agent.runtimes = []string{"pi"}

	rec := fx.do(http.MethodPost, "/summaries/settings", url.Values{})

	assert.NotContains(t, rec.Body.String(), `name="runtime"`)
	assert.NotContains(t, rec.Body.String(), `name="model"`)
	assert.NotContains(t, rec.Body.String(), `name="thinking"`)
}

// With the switch on and a runtime that has effort levels, the card offers them and selects the stored level.
func TestCardOffersTheEffortWhenTheSwitchIsOn(t *testing.T) {
	fx := newFixture()
	fx.setting.enabled = true
	fx.agent.runtimes = []string{"pi"}
	fx.agent.models = []string{"anthropic/haiku"}
	fx.agent.levels = []string{"low", "high"}
	fx.agent.choice = outbound.AgentChoice{Runtime: "pi", Model: "anthropic/haiku", Thinking: "high"}

	rec := fx.do(http.MethodPost, "/summaries/settings", url.Values{"enabled": {"true"}, "runtime": {"pi"}, "model": {"anthropic/haiku"}, "thinking": {"high"}})

	body := rec.Body.String()
	assert.Contains(t, body, `name="thinking"`)
	assert.Contains(t, body, `<option value="low">low</option>`)
	assert.Contains(t, body, `<option value="high" selected>high</option>`)
	assert.Contains(t, body, "Default effort")
	assert.NotRegexp(t, `disabled[^>]*name="thinking"`, body, "the effort select is enabled with levels to pick")
}

// A runtime without effort levels shows the effort select disabled, with no option to pick.
func TestCardDisablesTheEffortWhenTheRuntimeHasNoLevels(t *testing.T) {
	fx := newFixture()
	fx.setting.enabled = true
	fx.agent.runtimes = []string{"cursor"}
	fx.agent.choice = outbound.AgentChoice{Runtime: "cursor"}

	rec := fx.do(http.MethodPost, "/summaries/settings", url.Values{"enabled": {"true"}, "runtime": {"cursor"}})

	body := rec.Body.String()
	assert.Regexp(t, `<select[^>]*disabled[^>]*name="thinking"|<select[^>]*name="thinking"[^>]*disabled`, body)
}

// The form posts the effort with the agent, and the stored choice keeps it.
func TestSettingsPostStoresTheEffort(t *testing.T) {
	fx := newFixture()

	rec := fx.do(http.MethodPost, "/summaries/settings", url.Values{"enabled": {"true"}, "runtime": {"pi"}, "model": {"anthropic/haiku"}, "thinking": {"low"}})

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []outbound.AgentChoice{{Runtime: "pi", Model: "anthropic/haiku", Thinking: "low"}}, fx.agent.writes)
}

// A disabled select is not submitted: a runtime posted without the effort field stores an empty effort.
func TestSettingsPostWithoutTheEffortFieldStoresNoEffort(t *testing.T) {
	fx := newFixture()
	fx.agent.choice = outbound.AgentChoice{Runtime: "pi", Thinking: "low"}

	fx.do(http.MethodPost, "/summaries/settings", url.Values{"enabled": {"true"}, "runtime": {"cursor"}})

	assert.Equal(t, []outbound.AgentChoice{{Runtime: "cursor"}}, fx.agent.writes)
}

// The form posts the agent and the model with the switch; they are stored together.
func TestSettingsPostStoresTheAgentAndModel(t *testing.T) {
	fx := newFixture()

	rec := fx.do(http.MethodPost, "/summaries/settings", url.Values{"enabled": {"true"}, "runtime": {"pi"}, "model": {"anthropic/haiku"}})

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, []outbound.AgentChoice{{Runtime: "pi", Model: "anthropic/haiku"}}, fx.agent.writes)
	assert.Equal(t, []bool{true}, fx.setting.writes)
}

// A post that carries no agent fields (the checkbox alone) leaves the stored agent alone.
func TestSettingsPostWithoutAgentFieldsKeepsTheAgent(t *testing.T) {
	fx := newFixture()
	fx.agent.choice = outbound.AgentChoice{Runtime: "pi"}

	fx.do(http.MethodPost, "/summaries/settings", url.Values{"enabled": {"true"}})

	assert.Empty(t, fx.agent.writes)
	assert.Equal(t, outbound.AgentChoice{Runtime: "pi"}, fx.agent.choice)
}

// A failed agent save shows the generic message, not the cause.
func TestSettingsPostShowsAGenericMessageWhenTheAgentSaveFails(t *testing.T) {
	fx := newFixture()
	fx.agent.writeErr = errors.New("disk exploded")

	rec := fx.do(http.MethodPost, "/summaries/settings", url.Values{"enabled": {"true"}, "runtime": {"pi"}})

	assert.Contains(t, rec.Body.String(), "The setting could not be saved.")
	assert.NotContains(t, rec.Body.String(), "disk exploded")
}
