package inbound

import (
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"iworkflow/internal/modules/tasks/application"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
)

// AttachmentRoute serves the content of one image of a task. The module does not mount it: the
// composition root does, next to the other routes.
const AttachmentRoute = "/api/tasks/{task_id}/attachments/{attachment_id}"

// immutableCacheControl applies because an attachment never changes: each upload gets a new id, and
// editing a task only adds or removes attachments.
const immutableCacheControl = "private, max-age=31536000, immutable"

// genericContentType is the type of every file that is not an image. It is never a type the browser runs.
const genericContentType = "application/octet-stream"

// AttachmentHandler serves the stored files. Both identifiers must be UUIDs; anything else is a 404
// before the use case or the disk is touched.
type AttachmentHandler struct {
	getAttachment *application.GetTaskAttachment
}

// NewAttachmentHandler builds the handler over the use case.
func NewAttachmentHandler(getAttachment *application.GetTaskAttachment) *AttachmentHandler {
	return &AttachmentHandler{getAttachment: getAttachment}
}

// Serve writes the file: an image with its stored MIME type, shown inline; any other file as a download. Both are marked
// as not to be sniffed and cached for good.
func (h *AttachmentHandler) Serve(w http.ResponseWriter, r *http.Request) {
	taskID, attachmentID, ok := parseAttachmentIDs(chi.URLParam(r, "task_id"), chi.URLParam(r, "attachment_id"))
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	content, err := h.getAttachment.Execute(r.Context(), taskID, attachmentID)
	writeAttachment(w, content, err)
}

// parseAttachmentIDs reads both identifiers. The attachment id is written back in canonical form.
func parseAttachmentIDs(taskID string, attachmentID string) (models.TaskID, string, bool) {
	task, err := models.ParseTaskID(taskID)
	if err != nil {
		return models.TaskID{}, "", false
	}
	attachment, err := uuid.Parse(attachmentID)
	if err != nil {
		return models.TaskID{}, "", false
	}
	return task, attachment.String(), true
}

// writeAttachment turns the outcome of the use case into the response. An image keeps its stored type and is shown
// inline. Any other file is always served as a download under a generic type, whatever its stored type says: a page
// written in HTML or SVG is never run by the browser.
func writeAttachment(w http.ResponseWriter, content models.TaskAttachmentContent, err error) {
	switch {
	case errors.Is(err, werrors.NotFound("")):
		w.WriteHeader(http.StatusNotFound)
	case err != nil:
		slog.Error("could not serve an attachment", "error", err)
		w.WriteHeader(http.StatusInternalServerError)
	case models.IsAllowedImageMimeType(content.MimeType):
		writeContent(w, content.MimeType, "", content.Bytes)
	default:
		writeContent(w, genericContentType, downloadDisposition(content.Name), content.Bytes)
	}
}

// writeContent writes the bytes with their type, the no-sniff and cache headers, and the disposition when there is one.
func writeContent(w http.ResponseWriter, contentType string, disposition string, data []byte) {
	header := w.Header()
	header.Set("Content-Type", contentType)
	if disposition != "" {
		header.Set("Content-Disposition", disposition)
	}
	header.Set("Cache-Control", immutableCacheControl)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	// A failed write means the client went away; there is nobody left to report it to.
	_, _ = w.Write(data)
}

// downloadDisposition is the attachment header of a file: the browser saves it under the name the user gave it. The name
// is quoted and encoded by the mime package, so it cannot add a header of its own; a name it cannot encode leaves the
// header as the bare kind.
func downloadDisposition(name string) string {
	if value := mime.FormatMediaType("attachment", map[string]string{"filename": name}); value != "" {
		return value
	}
	return "attachment"
}
