package inbound

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/web"
	"iworkflow/internal/modules/code_hosting/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/code_hosting/presentation/components"
	"iworkflow/internal/modules/code_hosting/presentation/state"
)

// panelOutcome is what an action left to show in the panel of a task.
type panelOutcome struct {
	// err is the failure of the action; it replaces the state of the request in the panel.
	err error
	// notice confirms a successful action.
	notice state.Notice
	// confirming asks for the merge confirmation instead of the merge button.
	confirming bool
	// title keeps the title typed in the creation form.
	title string
	// pushFailed marks err as the failure of a push, which the sync strip shows with a retry.
	pushFailed bool
	// pollCount is how many automatic reloads came before this read; zero for anything but a poll.
	pollCount int
}

// workspaceOf is the project of a multi-project task a panel request is about; empty is the primary one.
func workspaceOf(r *http.Request) string {
	return r.URL.Query().Get("workspace")
}

// pollOf is the number of automatic reloads of the panel that came before this one. A missing, negative or
// malformed value counts as zero, so a manual read starts the count again.
func pollOf(r *http.Request) int {
	poll, err := strconv.Atoi(r.URL.Query().Get("poll"))
	if err != nil || poll < 0 {
		return 0
	}
	return poll
}

// showPanel renders the panel of a task. ?confirm=1 shows the merge confirmation; ?poll=N marks an automatic reload.
func (h *Handlers) showPanel(w http.ResponseWriter, r *http.Request) {
	confirming := r.URL.Query().Get("confirm") == "1"
	h.renderPanel(w, r, chi.URLParam(r, "id"), workspaceOf(r), panelOutcome{confirming: confirming, pollCount: pollOf(r)})
}

// createPanel opens the merge request of a task with the optional title of the form.
func (h *Handlers) createPanel(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	workspaceID := workspaceOf(r)
	input := dto.CreateMergeRequestFromForm(taskID, r.PostForm).ToInput()
	input.WorkspaceID = workspaceID
	_, err := h.createMergeRequest.Execute(r.Context(), input)
	h.renderPanel(w, r, taskID, workspaceID, panelOutcome{err: err, title: input.Title})
}

// mergePanel merges the open request of a task on the provider.
func (h *Handlers) mergePanel(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	workspaceID := workspaceOf(r)
	_, err := h.mergeMergeRequest.ExecuteFor(r.Context(), taskID, workspaceID, dto.RemoveSourceBranchFromForm(r.PostForm), dto.SquashFromForm(r.PostForm))
	h.renderPanel(w, r, taskID, workspaceID, panelOutcome{err: err})
}

// pushPanel publishes the branch of a task to origin.
func (h *Handlers) pushPanel(w http.ResponseWriter, r *http.Request) {
	taskID := chi.URLParam(r, "id")
	workspaceID := workspaceOf(r)
	err := h.pushBranch.ExecuteFor(r.Context(), taskID, workspaceID)
	notice := state.NoNotice
	if err == nil {
		notice = state.NoticePushed
	}
	h.renderPanel(w, r, taskID, workspaceID, panelOutcome{err: err, notice: notice, pushFailed: err != nil})
}

// renderPanel reads the request of the task again and renders the panel. Re-reading after every
// action keeps the panel in step with the provider. An action failure is shown instead of the state,
// as the Rust version did; a failed read leaves only the error.
func (h *Handlers) renderPanel(w http.ResponseWriter, r *http.Request, taskID string, workspaceID string, outcome panelOutcome) {
	ctx := r.Context()
	data := state.PanelData{
		TaskID:      taskID,
		WorkspaceID: workspaceID,
		Title:       outcome.title,
		Notice:      outcome.notice,
		Confirming:  outcome.confirming,
		PushFailed:  outcome.pushFailed,
		PollCount:   outcome.pollCount,
	}
	// The count is a nicety of the sync strip: when it cannot be read the strip offers the push alone.
	ahead, known, countErr := h.countUnpushed.ExecuteFor(ctx, taskID, workspaceID)
	data.Sync = state.SyncData{Ahead: ahead, Known: known, Unavailable: countErr != nil}
	status, readErr := h.getMergeRequest.ExecuteFor(ctx, taskID, workspaceID)
	switch {
	case readErr != nil:
		data.Err = readErr.Error()
	case status == nil:
		data.NoRequest = true
	default:
		view := dto.MergeRequestStatusFrom(*status)
		data.Status = &view
	}
	if outcome.err != nil {
		data.Err = outcome.err.Error()
	}
	web.Render(w, r, http.StatusOK, components.TaskMergeRequestBody(state.MergeRequestPanel(ctx, data)))
}
