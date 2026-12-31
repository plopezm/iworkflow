//nolint:contextcheck // templ components receive the request context at Render time; the linter cannot see through the closures
package inbound

import (
	"errors"
	"net/http"

	"iworkflow/internal/core/web"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/infrastructure/adapters/inbound/dto"
	"iworkflow/internal/modules/project_tree/presentation/components"
	"iworkflow/internal/modules/project_tree/presentation/state"
)

// RoutedFiles are the editor endpoints of a file, for a screen that mounts them under its own routes (a related project of a
// task). The editor posts to the routes it was given, so every request of the editor comes back to them. The caller checks
// the scope of the request before it calls these: they serve whatever scope the request names.
type RoutedFiles struct {
	h      *Handlers
	routes state.FileRoutes
}

// RoutedFiles returns the editor endpoints of a file under routes.
func (h *Handlers) RoutedFiles(routes state.FileRoutes) RoutedFiles {
	return RoutedFiles{h: h, routes: routes}
}

// Body renders the editor of the file as it is on disk.
func (f RoutedFiles) Body(w http.ResponseWriter, r *http.Request) { f.h.fileBody(w, r, f.routes) }

// Save writes the draft, with the same checks and answers as the project tree's own save.
func (f RoutedFiles) Save(w http.ResponseWriter, r *http.Request) { f.h.saveFile(w, r, f.routes) }

// State answers the state of the editor, as the project tree's own state endpoint does.
func (f RoutedFiles) State(w http.ResponseWriter, r *http.Request) { f.h.fileState(w, r, f.routes) }

// serveFileBody renders the editor as the file is on disk: the reload button and the discard button. It also clears the
// conflict notice, since the editor now holds the file on disk.
func (h *Handlers) serveFileBody(w http.ResponseWriter, r *http.Request) {
	h.fileBody(w, r, state.ProjectFileRoutes())
}

func (h *Handlers) fileBody(w http.ResponseWriter, r *http.Request, routes state.FileRoutes) {
	target, err := dto.DecodeTarget(r)
	if err != nil {
		renderError(w, r, err)
		return
	}
	view, err := h.fileView(r.Context(), target.Scope, target.Path, nil)
	if err != nil {
		renderError(w, r, err)
		return
	}
	view.Routes = routes
	web.Render(w, r, http.StatusOK, components.FileEditorReply(view))
}

// serveSaveFile writes the draft and renders the editor again. A failed save keeps the draft in the editor with the
// message, so nothing the user typed is lost, even when the file cannot be read back. A save refused because the file
// changed after the editor loaded it answers 409: the draft stays, and the notice offers reload-and-discard or overwrite.
func (h *Handlers) serveSaveFile(w http.ResponseWriter, r *http.Request) {
	h.saveFile(w, r, state.ProjectFileRoutes())
}

func (h *Handlers) saveFile(w http.ResponseWriter, r *http.Request, routes state.FileRoutes) {
	ctx := r.Context()
	form, err := dto.DecodeFileForm(r)
	if err != nil {
		renderError(w, r, err)
		return
	}
	saveErr := h.uc.WriteFile.Execute(ctx, form.Scope, form.Path, form.Content, form.Version, form.Overwrite)
	view, readErr := h.fileView(ctx, form.Scope, form.Path, &form.Content)
	if readErr != nil {
		view = state.FileView{Scope: form.Scope, Path: form.Path, Draft: form.Content, Version: form.Version, Base: form.Base}
	} else if saveErr != nil {
		// The draft is still the change of the version the editor loaded, not of the file on disk.
		view.Version = form.Version
		view.Base = form.Base
	}
	view.Routes = routes
	if version, conflict := fileConflict(saveErr); conflict {
		view.Conflict = version
		web.Render(w, r, http.StatusConflict, components.FileEditorReply(view))
		return
	}
	failure := saveErr
	if failure == nil {
		failure = readErr
	}
	if failure != nil {
		view.Error = userMessage(ctx, failure)
		web.Render(w, r, errorStatus(failure), components.FileEditor(view))
		return
	}
	web.Render(w, r, http.StatusOK, components.FileEditorReply(view))
}

// fileConflict reports the version on disk when err is a save refused because the file changed.
func fileConflict(err error) (string, bool) {
	var conflict treeerrors.Error
	if errors.As(err, &conflict) && errors.Is(conflict, treeerrors.FileConflict("")) {
		return conflict.Detail(), true
	}
	return "", false
}

// serveFileState answers the state of the editor. While the user types it answers the toolbar, the line marks and the
// conflict notice, out of band; the editor itself is not swapped, so the caret stays where the user types. A poll, sent
// every two seconds, also replaces a clean editor whose file changed on disk. An unreadable file has nothing to update.
func (h *Handlers) serveFileState(w http.ResponseWriter, r *http.Request) {
	h.fileState(w, r, state.ProjectFileRoutes())
}

func (h *Handlers) fileState(w http.ResponseWriter, r *http.Request, routes state.FileRoutes) {
	form, err := dto.DecodeFileForm(r)
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ctx := r.Context()
	view, err := h.fileView(ctx, form.Scope, form.Path, &form.Content)
	if err != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	view.Version = form.Version
	view.Base = form.Base
	view.Routes = routes
	diskVersion := models.FileVersion(view.Loaded)
	changed := diskVersion != form.Version
	dirty := view.Dirty()
	if changed && dirty {
		view.Conflict = diskVersion
	}
	if !form.Poll {
		web.Render(w, r, http.StatusOK, components.FileStateUpdate(view))
		return
	}
	if changed && !dirty {
		if fresh, freshErr := h.fileView(ctx, form.Scope, form.Path, nil); freshErr == nil {
			fresh.Routes = routes
			web.Render(w, r, http.StatusOK, components.FilePoll(fresh, true))
			return
		}
	}
	web.Render(w, r, http.StatusOK, components.FilePoll(view, false))
}

// serveFileRaw answers with the bytes of an image file. The content type comes from the extension, and the
// sandbox policy keeps an SVG from running anything if it is opened on its own.
func (h *Handlers) serveFileRaw(w http.ResponseWriter, r *http.Request) {
	target, err := dto.DecodeTarget(r)
	if err != nil {
		renderError(w, r, err)
		return
	}
	image, err := h.uc.ReadImage.Execute(r.Context(), target.Scope, target.Path)
	if err != nil {
		renderError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", image.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(image.Content); err != nil {
		return // the status is already sent; a failed write only means the client went away
	}
}
