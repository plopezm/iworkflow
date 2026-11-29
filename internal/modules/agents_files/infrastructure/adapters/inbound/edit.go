//nolint:contextcheck,wrapcheck // templ components receive the request context at Render time, and domain errors are returned unwrapped because their text is user-visible
package inbound

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/a-h/templ"

	coreui "iworkflow/internal/core/components"
	"iworkflow/internal/core/dock"
	"iworkflow/internal/core/web"
	agentserrors "iworkflow/internal/modules/agents_files/domain/errors"
	"iworkflow/internal/modules/agents_files/domain/models"
	"iworkflow/internal/modules/agents_files/presentation/components"
	"iworkflow/internal/modules/agents_files/presentation/pages"
	"iworkflow/internal/modules/agents_files/presentation/state"
)

// editTabFallbackTitle names the tab when the stored file cannot be read.
const editTabFallbackTitle = "AGENTS.md"

// EditTab is the dock route of the editor of one stored AGENTS.md: /agents-files/{id}/edit. The tab takes
// the description of the file; a file that cannot be read shows its message in the tab.
func (h *Handlers) EditTab() dock.Route {
	return dock.Route{
		Name:    "agents-file-edit",
		Pattern: "/agents-files/{id}/edit",
		Icon:    "§",
		Title: func(ctx context.Context, params dock.Params) string {
			view, err := h.editTabView(ctx, params["id"])
			if err != nil {
				return editTabFallbackTitle
			}
			return view.Description
		},
		Render: func(ctx context.Context, params dock.Params) templ.Component {
			view, err := h.editTabView(ctx, params["id"])
			if err != nil {
				return pages.AgentsFileEditPage(state.EditView{Description: editTabFallbackTitle, LoadError: state.ErrorText(err)})
			}
			return pages.AgentsFileEditPage(view)
		},
	}
}

// serveEditor renders the editor as the file is on disk: the reload and the discard buttons.
func (h *Handlers) serveEditor(w http.ResponseWriter, r *http.Request) {
	id, err := agentsFileID(r)
	if err != nil {
		renderError(w, r, err)
		return
	}
	view, err := h.editView(r.Context(), id)
	if err != nil {
		renderError(w, r, err)
		return
	}
	web.Render(w, r, http.StatusOK, components.Editor(view))
}

// serveSaveContent validates and writes the draft, then renders the editor again. A failed save keeps the
// draft in the editor with the message, and the editor shows the content on disk as the loaded version.
func (h *Handlers) serveSaveContent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := agentsFileID(r)
	if err != nil {
		renderError(w, r, err)
		return
	}
	if err := r.ParseForm(); err != nil {
		web.Render(w, r, http.StatusBadRequest, coreui.ErrorText(err.Error()))
		return
	}
	content := normalizeLineBreaks(r.PostForm.Get("content"))
	if _, lookupErr := h.read.Execute(ctx, id); errors.Is(lookupErr, agentserrors.NotFound("")) {
		renderError(w, r, lookupErr)
		return
	}
	saveErr := h.updateContent.Execute(ctx, id, content)
	view, readErr := h.editView(ctx, id)
	if readErr != nil {
		// The file cannot be read back: the draft is all the editor has to show.
		view = state.EditView{ID: id.String(), Draft: content}
	}
	if saveErr != nil {
		view.Draft = content
	}
	failure := saveErr
	if failure == nil {
		failure = readErr
	}
	if failure != nil {
		view.Error = state.ErrorText(failure)
		web.Render(w, r, statusFor(failure), components.Editor(view))
		return
	}
	web.Render(w, r, http.StatusOK, components.Editor(view))
}

// serveEditState answers each change of the draft with the toolbar and the gutter, out of band. The
// editor itself is not swapped, so the caret stays where the user types. An unknown or malformed
// identifier has nothing to update: the response is empty.
func (h *Handlers) serveEditState(w http.ResponseWriter, r *http.Request) {
	id, err := agentsFileID(r)
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	view, err := h.editView(r.Context(), id)
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	view.Draft = normalizeLineBreaks(r.PostForm.Get("content"))
	web.Render(w, r, http.StatusOK, components.EditorStateUpdate(view))
}

// editTabView builds the view of the editor tab from the raw identifier of the path.
func (h *Handlers) editTabView(ctx context.Context, rawID string) (state.EditView, error) {
	id, err := models.ParseAgentsFileID(rawID)
	if err != nil {
		return state.EditView{}, err
	}
	return h.editView(ctx, id)
}

// editView reads the stored file. The content on disk is both the draft and the loaded version.
func (h *Handlers) editView(ctx context.Context, id models.AgentsFileID) (state.EditView, error) {
	stored, err := h.read.Execute(ctx, id)
	if err != nil {
		return state.EditView{}, err
	}
	return state.EditView{
		ID:          id.String(),
		Description: stored.File.Description,
		Draft:       stored.Content,
		Loaded:      stored.Content,
	}, nil
}

// normalizeLineBreaks turns the CRLF line breaks that browsers submit from a textarea into LF, as the
// editor works with LF.
func normalizeLineBreaks(content string) string {
	return strings.ReplaceAll(content, "\r\n", "\n")
}
