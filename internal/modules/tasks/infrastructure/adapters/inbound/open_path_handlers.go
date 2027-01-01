package inbound

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path"

	"github.com/go-chi/chi/v5"

	"iworkflow/internal/core/i18n"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/presentation/state"
)

// OpenPathRoute opens a path of the disk that the agent wrote in the chat. POST, form field "path".
const OpenPathRoute = "/tasks/{id}/open-path"

// PreviewImageRoute serves an image of the disk that the agent wrote in the chat. GET, query parameter "path".
const PreviewImageRoute = "/tasks/{id}/preview-image"

// FileLinkRoute names the file panel target of a path of the chat. GET, query parameter "path". It answers 404 when the panel
// cannot show the path, and the page then opens it with the system.
const FileLinkRoute = "/tasks/{id}/file-link"

// taskScopePrefix starts the scope of the worktree of a task in the file panel keys. It is the wire form of a task scope in
// project_tree, so a file named by the chat and by the search has the same key and opens in the same tab.
const taskScopePrefix string = "task:"

// maxOpenPathBytes bounds the body of the request: a path is short.
const maxOpenPathBytes int64 = 8 << 10

// Texts of the open-path endpoint. The page script shows them as the tooltip of the link that failed.
var (
	msgOpenPathInvalid = i18n.Msg{
		En: "This path cannot be opened.",
		Es: "No se puede abrir esta ruta.",
		Zh: "无法打开此路径。",
		De: "Dieser Pfad kann nicht geöffnet werden.",
		Fr: "Ce chemin ne peut pas être ouvert.",
	}
	msgOpenPathBlocked = i18n.Msg{
		En: "Programs and scripts are not opened from the chat.",
		Es: "Los programas y scripts no se abren desde el chat.",
		Zh: "不会从聊天中打开程序和脚本。",
		De: "Programme und Skripte werden nicht aus dem Chat geöffnet.",
		Fr: "Les programmes et scripts ne s’ouvrent pas depuis le chat.",
	}
	msgOpenPathMissing = i18n.Msg{
		En: "This path does not exist.",
		Es: "Esta ruta no existe.",
		Zh: "此路径不存在。",
		De: "Dieser Pfad existiert nicht.",
		Fr: "Ce chemin n’existe pas.",
	}
	msgOpenPathTooLarge = i18n.Msg{
		En: "This image is too large to be previewed.",
		Es: "Esta imagen es demasiado grande para previsualizarla.",
		Zh: "此图片太大，无法预览。",
		De: "Dieses Bild ist zu groß für die Vorschau.",
		Fr: "Cette image est trop volumineuse pour être affichée.",
	}
	msgOpenPathFailed = i18n.Msg{
		En: "The path could not be opened.",
		Es: "No se pudo abrir la ruta.",
		Zh: "无法打开该路径。",
		De: "Der Pfad konnte nicht geöffnet werden.",
		Fr: "Le chemin n’a pas pu être ouvert.",
	}
)

// PathOpenerUseCase opens a path of the chat of a task. *application.OpenTaskPath satisfies it.
type PathOpenerUseCase interface {
	Execute(ctx context.Context, id models.TaskID, raw string) error
}

// ImagePreviewUseCase reads an image of the chat of a task. *application.PreviewTaskImage satisfies it.
type ImagePreviewUseCase interface {
	Execute(ctx context.Context, id models.TaskID, raw string) (models.PreviewImage, error)
}

// FileLinkUseCase resolves a path of the chat to the file the file panel shows for it. *application.OpenTaskFileLink
// satisfies it.
type FileLinkUseCase interface {
	Execute(ctx context.Context, id models.TaskID, raw string) (models.TaskFileLink, bool)
}

// OpenPathHandlers serves the links to the disk of the chat.
type OpenPathHandlers struct {
	uc       PathOpenerUseCase
	preview  ImagePreviewUseCase
	fileLink FileLinkUseCase
}

// NewOpenPathHandlers builds the handlers over the use case.
func NewOpenPathHandlers(uc PathOpenerUseCase) *OpenPathHandlers {
	return &OpenPathHandlers{uc: uc}
}

// WithPreview adds the image preview endpoint, served by the use case.
func (h *OpenPathHandlers) WithPreview(uc ImagePreviewUseCase) *OpenPathHandlers {
	h.preview = uc
	return h
}

// WithFileLink adds the file panel target endpoint, served by the use case.
func (h *OpenPathHandlers) WithFileLink(uc FileLinkUseCase) *OpenPathHandlers {
	h.fileLink = uc
	return h
}

// Mount registers the endpoints.
func (h *OpenPathHandlers) Mount(r chi.Router) {
	r.Post(OpenPathRoute, h.open)
	if h.preview != nil {
		r.Get(PreviewImageRoute, h.previewImage)
	}
	if h.fileLink != nil {
		r.Get(FileLinkRoute, h.fileLinkTarget)
	}
}

// fileLinkReply is the file panel target of a path of the chat: the panel key, the title of its tab, its editor URL and its
// line (0 for the top). The page hands it to the file panel as the open-file event.
type fileLinkReply struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Line  int    `json:"line"`
}

// fileLinkReplyOf names a file the way the search does: the key, the title and the editor URL of the file of the task or of
// the related workspace that holds it.
func fileLinkReplyOf(taskID string, link models.TaskFileLink) fileLinkReply {
	if link.WorkspaceID != "" {
		return fileLinkReply{
			Key:   state.SearchKey(link.WorkspaceID, link.Path),
			Title: path.Base(link.Path),
			URL:   state.RelatedFileEditorPath(taskID, link.WorkspaceID, link.Path),
			Line:  link.Line,
		}
	}
	return fileLinkReply{
		Key:   state.SearchKey(taskScopePrefix+taskID, link.Path),
		Title: path.Base(link.Path),
		URL:   state.FileEditorPath(taskID, taskID, link.Path),
		Line:  link.Line,
	}
}

// fileLinkTarget answers the file panel target of a path of the chat as JSON. The answer is the panel's own address of the
// file, so the file is read only through the guarded editor routes; a path the panel cannot show is 404 with no body.
func (h *OpenPathHandlers) fileLinkTarget(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, msgInvalidTask.T(ctx), http.StatusBadRequest)
		return
	}
	raw := r.URL.Query().Get("path")
	if int64(len(raw)) > maxOpenPathBytes {
		http.Error(w, msgOpenPathInvalid.T(ctx), http.StatusRequestEntityTooLarge)
		return
	}
	link, ok := h.fileLink.Execute(ctx, id, raw)
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(fileLinkReplyOf(id.String(), link)); err != nil {
		slog.Error("could not write a file link of the chat", "error", err)
	}
}

// previewImage answers the bytes of an image of the chat. The content type comes from the extension, never from the
// content, and the browser is told not to sniff it.
func (h *OpenPathHandlers) previewImage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, msgInvalidTask.T(ctx), http.StatusBadRequest)
		return
	}
	image, err := h.preview.Execute(ctx, id, r.URL.Query().Get("path"))
	if err != nil {
		status, message := openPathFailure(ctx, err)
		http.Error(w, message, status)
		return
	}
	w.Header().Set("Content-Type", image.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-cache")
	if _, err := w.Write(image.Data); err != nil {
		slog.Error("could not write a previewed image", "error", err)
	}
}

// open answers 204 when the path was handed to the system, and a status with a plain text reason otherwise.
func (h *OpenPathHandlers) open(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := models.ParseTaskID(chi.URLParam(r, "id"))
	if err != nil {
		http.Error(w, msgInvalidTask.T(ctx), http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxOpenPathBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, msgOpenPathInvalid.T(ctx), http.StatusBadRequest)
		return
	}
	if err := h.uc.Execute(ctx, id, r.PostForm.Get("path")); err != nil {
		status, message := openPathFailure(ctx, err)
		http.Error(w, message, status)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// openPathFailure maps a failure to its status and its message. Unknown failures are logged, never shown.
func openPathFailure(ctx context.Context, err error) (int, string) {
	switch {
	case errors.Is(err, werrors.NotFound("")):
		return http.StatusNotFound, msgInvalidTask.T(ctx)
	case errors.Is(err, werrors.ErrOpenPathInvalid):
		return http.StatusUnprocessableEntity, msgOpenPathInvalid.T(ctx)
	case errors.Is(err, werrors.ErrOpenPathBlocked):
		return http.StatusForbidden, msgOpenPathBlocked.T(ctx)
	case errors.Is(err, werrors.ErrOpenPathTooLarge):
		return http.StatusRequestEntityTooLarge, msgOpenPathTooLarge.T(ctx)
	case errors.Is(err, werrors.ErrOpenPathMissing):
		return http.StatusNotFound, msgOpenPathMissing.T(ctx)
	}
	slog.Error("could not open a path of the chat", "error", err)
	return http.StatusInternalServerError, msgOpenPathFailed.T(ctx)
}
