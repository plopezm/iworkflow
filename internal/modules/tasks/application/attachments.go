//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"log/slog"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// ListTaskAttachments returns the metadata of the files of a task, ordered by position. It does not
// touch the disk: the content is served separately by GetTaskAttachment.
type ListTaskAttachments struct {
	attachments outbound.TaskAttachmentRepository
}

// NewListTaskAttachments builds the use case.
func NewListTaskAttachments(attachments outbound.TaskAttachmentRepository) *ListTaskAttachments {
	return &ListTaskAttachments{attachments: attachments}
}

// Execute lists the metadata of the task images.
func (u *ListTaskAttachments) Execute(ctx context.Context, id models.TaskID) ([]models.StoredAttachment, error) {
	return u.attachments.ListByTask(ctx, id)
}

// GetTaskAttachment returns the content of one file of a task. The file path comes from the stored
// metadata of that task, never from the identifier received: a file of another task counts as missing.
type GetTaskAttachment struct {
	attachments outbound.TaskAttachmentRepository
	storage     outbound.AttachmentStorage
}

// NewGetTaskAttachment builds the use case.
func NewGetTaskAttachment(attachments outbound.TaskAttachmentRepository, storage outbound.AttachmentStorage) *GetTaskAttachment {
	return &GetTaskAttachment{attachments: attachments, storage: storage}
}

// Execute returns the name, the bytes and the MIME type of the file, or NotFound.
func (u *GetTaskAttachment) Execute(ctx context.Context, id models.TaskID, attachmentID string) (models.TaskAttachmentContent, error) {
	stored, err := u.attachments.ListByTask(ctx, id)
	if err != nil {
		return models.TaskAttachmentContent{}, err
	}
	for _, attachment := range stored {
		if attachment.ID != attachmentID {
			continue
		}
		bytes, err := u.storage.ReadBytes(ctx, attachment.Path)
		if err != nil {
			return models.TaskAttachmentContent{}, err
		}
		return models.TaskAttachmentContent{Name: attachment.Name, MimeType: attachment.MimeType, Bytes: bytes}, nil
	}
	return models.TaskAttachmentContent{}, werrors.NotFound("adjunto " + attachmentID)
}

// attachedFolderDirs returns the folder of the files of a task as the one folder the agent may read: nil unless the task
// has a file that is not an image. An image is read through the prompt and needs no folder, so a task with only images
// gets no extra folder.
func attachedFolderDirs(ctx context.Context, attachments outbound.TaskAttachmentRepository, storage outbound.AttachmentStorage, id models.TaskID) ([]string, error) {
	stored, err := attachments.ListByTask(ctx, id)
	if err != nil {
		return nil, err
	}
	if !hasFileAttachment(stored) {
		return nil, nil
	}
	folder, err := storage.AbsolutePath(id.String())
	if err != nil {
		return nil, werrors.Storage("no se pudo localizar la carpeta de adjuntos: " + err.Error())
	}
	return []string{folder}, nil
}

// hasFileAttachment reports whether one of the stored attachments is a file that is not an image.
func hasFileAttachment(stored []models.StoredAttachment) bool {
	for _, attachment := range stored {
		if !models.IsAllowedImageMimeType(attachment.MimeType) {
			return true
		}
	}
	return false
}

// AttachmentCleanup removes the image metadata and the image folder of a task, best effort: failures
// are logged and never returned to the use case that asks for the cleanup.
type AttachmentCleanup struct {
	attachments outbound.TaskAttachmentRepository
	storage     outbound.AttachmentStorage
}

// NewAttachmentCleanup builds the service.
func NewAttachmentCleanup(attachments outbound.TaskAttachmentRepository, storage outbound.AttachmentStorage) *AttachmentCleanup {
	return &AttachmentCleanup{attachments: attachments, storage: storage}
}

// CleanupTask deletes the metadata rows, then the folder. A failure of the first step does not skip the second.
func (c *AttachmentCleanup) CleanupTask(ctx context.Context, id models.TaskID) {
	if err := c.attachments.DeleteByTask(ctx, id); err != nil {
		slog.Warn("could not delete the task attachments from the database", "task_id", id.String(), "error", err)
	}
	if err := c.storage.DeleteTaskDir(ctx, id); err != nil {
		slog.Warn("could not delete the task attachment files", "task_id", id.String(), "error", err)
	}
}
