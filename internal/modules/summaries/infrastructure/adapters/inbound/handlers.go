// Package inbound holds the HTTP handlers of the summaries module: they decode the request, call a use case and
// render a fragment or serve a file. They hold no business logic.
//
//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/summaries/application"
	sumerrors "iworkflow/internal/modules/summaries/domain/errors"
	"iworkflow/internal/modules/summaries/domain/models"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
	"iworkflow/internal/modules/summaries/presentation/pages"
	"iworkflow/internal/modules/summaries/presentation/state"

	shared "iworkflow/internal/core/components"
)

const (
	timeLayout = "2006-01-02 15:04"
	kilobyte   = 1024
)

type candidatesUseCase interface {
	Execute(ctx context.Context, rng models.Range) (application.Candidates, error)
}

type jobs interface {
	Start(rng models.Range) error
	Snapshot() application.JobSnapshot
}

type listUseCase interface {
	Execute(ctx context.Context) ([]outbound.StoredSummary, error)
}

type readUseCase interface {
	Execute(ctx context.Context, name string) (string, error)
}

type deleteUseCase interface {
	Execute(ctx context.Context, name string) error
}

type pdfUseCase interface {
	Execute(ctx context.Context, name string) ([]byte, error)
}

type getSettingUseCase interface {
	Execute(ctx context.Context) (bool, error)
}

type setSettingUseCase interface {
	Execute(ctx context.Context, enabled bool) error
}

type getAgentUseCase interface {
	Execute(ctx context.Context) (application.AgentOptions, error)
}

type setAgentUseCase interface {
	Execute(ctx context.Context, choice outbound.AgentChoice) error
}

// Deps are the use cases the handlers call and the clock that sets the default range. GetSetting and SetSetting
// read and store the switch that makes the summaries use an agent.
type Deps struct {
	Candidates candidatesUseCase
	Jobs       jobs
	List       listUseCase
	Read       readUseCase
	Delete     deleteUseCase
	PDF        pdfUseCase
	GetSetting getSettingUseCase
	SetSetting setSettingUseCase
	GetAgent   getAgentUseCase
	SetAgent   setAgentUseCase
	Now        func() time.Time
}

// Handlers serves the summaries screen.
type Handlers struct {
	deps Deps
}

// NewHandlers builds the handlers.
func NewHandlers(deps Deps) *Handlers {
	return &Handlers{deps: deps}
}

// Mount registers the fragment and file routes. The screen itself is a dock tab.
func (h *Handlers) Mount(r chi.Router) {
	r.Get(state.CandidatesPath, h.candidates)
	r.Post(state.GeneratePath, h.generate)
	r.Get(state.JobPath, h.job)
	r.Get(state.FilesPath, h.files)
	r.Delete(state.FilesPath+"/{name}", h.delete)
	r.Get(state.FilesPath+"/{name}/viewer", h.viewer)
	r.Get(state.FilesPath+"/{name}/pdf", h.pdf)
	r.Get(state.FilesPath+"/{name}/md", h.markdown)
	r.Post(state.CaptureSettingPath, h.saveSetting)
}

// Tab renders the screen with the current week, Monday to Friday, as the starting range.
func (h *Handlers) Tab(ctx context.Context) templ.Component {
	now := h.deps.Now()
	week := models.WorkWeek(now)
	return pages.SummariesPage(state.Page{
		From:  week.From().Format(state.DateLayout),
		To:    week.To().Format(state.DateLayout),
		Agent: h.setting(ctx, ""),
	})
}

// setting is the switch for the view: the stored value, or the read error, which counts as off. A save error of the
// same request is shown next to the stored value.
func (h *Handlers) setting(ctx context.Context, saveErr string) state.Setting {
	enabled, err := h.deps.GetSetting.Execute(ctx)
	if err != nil {
		web.LogError(ctx, "read the summary setting failed", err)
		return state.Setting{Error: pages.SettingReadFailedText(ctx)}
	}
	view := state.Setting{Enabled: enabled, Error: saveErr}
	options, err := h.deps.GetAgent.Execute(ctx)
	if err != nil {
		web.LogError(ctx, "read the summary agent failed", err)
		view.Error = pages.SettingReadFailedText(ctx)
		return view
	}
	view.Runtime, view.Model, view.Thinking = options.Choice.Runtime, options.Choice.Model, options.Choice.Thinking
	view.Runtimes, view.Models, view.ThinkingLevels = options.Runtimes, options.Models, options.Thinking
	return view
}

// saveSetting stores the checkbox (form field enabled, "true" when on) and, when the form carries them, the agent,
// its model and its effort (fields runtime, model and thinking; the selects only exist while the switch is on). It
// answers with the card read again, so a failed save shows the stored value.
func (h *Handlers) saveSetting(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	saveErr := ""
	if err := h.deps.SetSetting.Execute(r.Context(), r.PostForm.Get("enabled") == "true"); err != nil {
		web.LogError(r.Context(), "store the summary setting failed", err)
		saveErr = pages.SettingSaveFailedText(r.Context())
	}
	if r.PostForm.Has("runtime") {
		choice := outbound.AgentChoice{Runtime: r.PostForm.Get("runtime"), Model: r.PostForm.Get("model"), Thinking: r.PostForm.Get("thinking")}
		if err := h.deps.SetAgent.Execute(r.Context(), choice); err != nil {
			web.LogError(r.Context(), "store the summary agent failed", err)
			saveErr = pages.SettingSaveFailedText(r.Context())
		}
	}
	web.Render(w, r, http.StatusOK, pages.AgentSettingCard(h.setting(r.Context(), saveErr)))
}

// parseRange reads the two dates of the form. The message is ready to show.
func (h *Handlers) parseRange(r *http.Request) (models.Range, string) {
	location := h.deps.Now().Location()
	from, errFrom := time.ParseInLocation(state.DateLayout, r.FormValue("from"), location)
	to, errTo := time.ParseInLocation(state.DateLayout, r.FormValue("to"), location)
	if errFrom != nil || errTo != nil {
		return models.Range{}, pages.InvalidDateText(r.Context())
	}
	rng, err := models.NewRange(from, to)
	if err != nil {
		return models.Range{}, pages.InvalidRangeText(r.Context())
	}
	return rng, ""
}

func (h *Handlers) candidates(w http.ResponseWriter, r *http.Request) {
	rng, message := h.parseRange(r)
	if message != "" {
		web.Render(w, r, http.StatusOK, pages.CandidatesPanel(state.Candidates{Error: message}))
		return
	}
	found, err := h.deps.Candidates.Execute(r.Context(), rng)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	web.Render(w, r, http.StatusOK, pages.CandidatesPanel(state.Candidates{Done: taskRows(found.Done), InProgress: taskRows(found.InProgress)}))
}

func (h *Handlers) generate(w http.ResponseWriter, r *http.Request) {
	rng, message := h.parseRange(r)
	if message != "" {
		web.Render(w, r, http.StatusOK, shared.ErrorText(message))
		return
	}
	if err := h.deps.Jobs.Start(rng); err != nil && !errors.Is(err, application.ErrJobRunning) {
		h.fail(w, r, err)
		return
	}
	web.Render(w, r, http.StatusOK, pages.JobPanel(jobView(h.deps.Jobs.Snapshot())))
}

// job answers the poll of the progress panel. The client says which state it shows; the files event is raised
// once, when a job it saw running has ended.
func (h *Handlers) job(w http.ResponseWriter, r *http.Request) {
	snap := h.deps.Jobs.Snapshot()
	ended := snap.State == application.JobDone || snap.State == application.JobFailed
	if ended && r.URL.Query().Get("prev") == string(application.JobRunning) {
		web.Trigger(w, state.FilesChanged)
	}
	web.Render(w, r, http.StatusOK, pages.JobPanel(jobView(snap)))
}

// delete removes one summary and answers with the refreshed list, which replaces the one on the page.
func (h *Handlers) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.deps.Delete.Execute(r.Context(), fileName(r)); err != nil {
		h.fail(w, r, err)
		return
	}
	// The file is gone whatever happens next. When the list cannot be read, answer with no content and ask the page to
	// reload it, instead of an error that would suggest the delete failed.
	list, err := h.deps.List.Execute(r.Context())
	if err != nil {
		web.LogError(r.Context(), "list summaries after delete failed", err)
		web.Trigger(w, state.FilesChanged)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	web.Render(w, r, http.StatusOK, pages.FilesList(filesView(list)))
}

func (h *Handlers) files(w http.ResponseWriter, r *http.Request) {
	list, err := h.deps.List.Execute(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	web.Render(w, r, http.StatusOK, pages.FilesList(filesView(list)))
}

func filesView(list []outbound.StoredSummary) state.Files {
	items := make([]state.File, 0, len(list))
	for _, item := range list {
		items = append(items, state.File{
			Name:    item.Name,
			Created: item.CreatedAt.Format(timeLayout),
			Size:    formatSize(item.Size),
			View:    state.FilePath(item.Name, "viewer"),
			PDF:     state.FilePath(item.Name, "pdf"),
			MD:      state.FilePath(item.Name, "md"),
			Delete:  state.FilePath(item.Name, ""),
		})
	}
	return state.Files{Items: items}
}

func (h *Handlers) viewer(w http.ResponseWriter, r *http.Request) {
	name := fileName(r)
	if _, err := h.deps.Read.Execute(r.Context(), name); err != nil {
		h.fail(w, r, err)
		return
	}
	web.Render(w, r, http.StatusOK, pages.PDFViewer(state.Viewer{Name: name, PDF: state.FilePath(name, "pdf")}))
}

func (h *Handlers) pdf(w http.ResponseWriter, r *http.Request) {
	name := fileName(r)
	data, err := h.deps.PDF.Execute(r.Context(), name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	disposition := "inline"
	if r.URL.Query().Get("download") != "" {
		disposition = "attachment"
	}
	writeFile(w, "application/pdf", disposition, application.PDFName(name), data)
}

func (h *Handlers) markdown(w http.ResponseWriter, r *http.Request) {
	name := fileName(r)
	text, err := h.deps.Read.Execute(r.Context(), name)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeFile(w, "text/markdown; charset=utf-8", "attachment", name, []byte(text))
}

// fail answers a missing or invalid file with 404 and anything else with a generic 500: internal details stay in the log.
func (h *Handlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, sumerrors.ErrInvalidName) {
		http.NotFound(w, r)
		return
	}
	web.LogError(r.Context(), "summaries request failed", err)
	http.Error(w, pages.UnexpectedText(r.Context()), http.StatusInternalServerError)
}

func fileName(r *http.Request) string {
	raw := chi.URLParam(r, "name")
	name, err := url.PathUnescape(raw)
	if err != nil {
		return raw
	}
	return name
}

func writeFile(w http.ResponseWriter, contentType string, disposition string, filename string, data []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": filename}))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data) //nolint:errcheck // The client may have gone away; there is nobody left to tell.
}

func taskRows(tasks []outbound.TaskInfo) []state.Task {
	rows := make([]state.Task, 0, len(tasks))
	for _, task := range tasks {
		rows = append(rows, state.Task{ID: task.ID, Title: task.Title, Status: task.Status, Updated: task.UpdatedAt.Format(timeLayout)})
	}
	return rows
}

func jobView(snap application.JobSnapshot) state.Job {
	return state.Job{
		Running:  snap.State == application.JobRunning,
		Finished: snap.State == application.JobDone,
		Failed:   snap.State == application.JobFailed,
		Done:     snap.Done,
		Total:    snap.Total,
		Name:     snap.Name,
		Error:    snap.Error,
		PollPath: state.PollPathFor(string(snap.State)),
	}
}

func formatSize(bytes int64) string {
	if bytes < kilobyte {
		return fmt.Sprintf("%d B", bytes)
	}
	return fmt.Sprintf("%.1f KB", float64(bytes)/kilobyte)
}
