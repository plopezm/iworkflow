//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// UpdateInput is the editable data of a backlog task, with the attachment changes of the same form.
type UpdateInput struct {
	Title    string
	Prompt   string
	Priority models.TaskPriority
	Limits   models.ResourceLimits
	Agent    models.TaskAgentOptions
	// ViewMode is the mode of the task; empty makes it follow the default agent mode of the user.
	ViewMode models.AgentViewMode
	// NodeID is the irelay node the task runs on; empty means this PC. It is editable only while the task is in backlog.
	NodeID      string
	BaseBranch  *string
	Attachments []models.FileAttachment
	RemoveIDs   []string
	// RelatedProjectIDs replaces the stored related projects; an empty list clears them.
	RelatedProjectIDs []string
	// ReplaceProjects makes Projects replace the stored editable projects (an empty list clears them). Without it the
	// stored ones stay as they are, so an input that does not know about them (the JSON API) never drops them.
	ReplaceProjects bool
	Projects        []models.TaskProject
}

// UpdateTask edits the title, prompt, priority, limits and base branch of a task in backlog (same
// validation as on creation), removes the attachments asked for and adds the new ones.
type UpdateTask struct {
	lifecycle   *TaskLifecycle
	attachments outbound.TaskAttachmentRepository
	storage     outbound.AttachmentStorage
	newUUID     UUIDGenerator
	// nodes tells which irelay nodes a task may run on. Nil means there are none: a task that names a node is refused.
	nodes outbound.NodeCatalog
}

// SetNodeCatalog sets the catalog of the irelay nodes a task may run on.
func (u *UpdateTask) SetNodeCatalog(nodes outbound.NodeCatalog) {
	u.nodes = nodes
}

// NewUpdateTask builds the use case.
func NewUpdateTask(lifecycle *TaskLifecycle, attachments outbound.TaskAttachmentRepository, storage outbound.AttachmentStorage, newUUID UUIDGenerator) *UpdateTask {
	return &UpdateTask{lifecycle: lifecycle, attachments: attachments, storage: storage, newUUID: newUUID}
}

// Execute applies the update and returns the task as it now is.
func (u *UpdateTask) Execute(ctx context.Context, id models.TaskID, input UpdateInput) (models.Task, error) {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return models.Task{}, err
	}
	if !task.Status.CanEdit() {
		return models.Task{}, invalidState("editar", task.Status)
	}
	validated, err := models.NewTask{
		WorkspaceID:       task.WorkspaceID,
		Title:             input.Title,
		Prompt:            input.Prompt,
		Priority:          input.Priority,
		Limits:            input.Limits,
		Agent:             input.Agent,
		ViewMode:          input.ViewMode,
		NodeID:            input.NodeID,
		BaseBranch:        input.BaseBranch,
		RelatedProjectIDs: input.RelatedProjectIDs,
		Projects:          input.Projects,
	}.Validated()
	if err != nil {
		return models.Task{}, err
	}
	// Read-only check before the write: a missing related workspace must not reach the transaction.
	if err := ensureWorkspacesExist(ctx, u.lifecycle, validated.RelatedProjectIDs); err != nil {
		return models.Task{}, err
	}
	if err := ensureWorkspacesExist(ctx, u.lifecycle, projectIDs(validated.Projects)); err != nil {
		return models.Task{}, err
	}
	// Read-only check before the write: a node that is not available changes nothing.
	if err := ensureNodeAvailable(ctx, u.nodes, validated.NodeID); err != nil {
		return models.Task{}, err
	}
	// As on creation: without a chosen branch, the workspace base branch.
	baseBranch := ""
	if validated.BaseBranch != nil {
		baseBranch = *validated.BaseBranch
	} else {
		workspace, err := u.lifecycle.Workspace(ctx, task.WorkspaceID)
		if err != nil {
			return models.Task{}, err
		}
		baseBranch = workspace.BaseBranch
	}
	files, err := models.ValidateAllFiles(input.Attachments)
	if err != nil {
		return models.Task{}, err
	}
	var removableIDs []string
	if len(files) > 0 || len(input.RemoveIDs) > 0 {
		existing, err := u.attachments.ListByTask(ctx, id)
		if err != nil {
			return models.Task{}, err
		}
		for _, attachment := range existing {
			if slices.Contains(input.RemoveIDs, attachment.ID) {
				removableIDs = append(removableIDs, attachment.ID)
			}
		}
		remaining := len(existing) - len(removableIDs)
		if remaining+len(files) > models.MaxAttachmentsPerTask {
			return models.Task{}, werrors.InvalidAttachment(fmt.Sprintf("máximo %d archivos por tarea", models.MaxAttachmentsPerTask))
		}
	}
	// The node is written first, only while the task is in backlog. When that write fails, or the task left backlog, the
	// details are not written at all: nothing is half-applied.
	nodeChanged := validated.NodeID != task.NodeID
	if nodeChanged {
		stored, err := u.lifecycle.Repository().SetNodeIfBacklog(ctx, id, validated.NodeID)
		if err != nil {
			return models.Task{}, fmt.Errorf("write the node of the task: %w", err)
		}
		if !stored {
			return models.Task{}, u.lifecycle.Conflict(ctx, id, "editar")
		}
	}
	// The details, the related projects and (when the input carries them) the editable projects are one write: a failure
	// leaves all of them as they were.
	updated, err := u.lifecycle.Repository().UpdateDetailsRelatedAndProjectsIfBacklog(ctx, id, validated.Title, validated.Prompt, validated.Priority, validated.Limits, baseBranch, validated.Agent, validated.ViewMode, validated.RelatedProjectIDs, validated.Projects, input.ReplaceProjects)
	if err != nil {
		u.restoreNode(ctx, id, task.NodeID, nodeChanged)
		return models.Task{}, err
	}
	if !updated {
		u.restoreNode(ctx, id, task.NodeID, nodeChanged)
		return models.Task{}, u.lifecycle.Conflict(ctx, id, "editar")
	}
	if len(removableIDs) > 0 {
		if err := u.removeAttachments(ctx, id, removableIDs); err != nil {
			return models.Task{}, err
		}
	}
	if len(files) > 0 {
		if err := u.storeNewAttachments(ctx, id, files); err != nil {
			return models.Task{}, err
		}
	}
	if err := u.lifecycle.NotifyChanged(ctx, id); err != nil {
		return models.Task{}, err
	}
	task.Title = validated.Title
	task.Prompt = validated.Prompt
	task.Priority = validated.Priority
	task.Limits = validated.Limits
	task.Agent = validated.Agent
	task.ViewMode = validated.ViewMode
	task.BaseBranch = baseBranch
	task.NodeID = validated.NodeID
	return task, nil
}

// restoreNode puts the node back when the details write that followed it failed, so a failed edit changes nothing. It is
// best-effort and detached from the request: a failure is logged, and the error of the edit is the one returned.
func (u *UpdateTask) restoreNode(ctx context.Context, id models.TaskID, previous string, changed bool) {
	if !changed {
		return
	}
	if _, err := u.lifecycle.Repository().SetNodeIfBacklog(context.WithoutCancel(ctx), id, previous); err != nil {
		slog.Warn("could not restore the node of a task after a failed edit", "task_id", id.String(), "error", err)
	}
}

// storeNewAttachments writes the new files first and then their metadata. Only the files written by this
// call are removed when something fails.
func (u *UpdateTask) storeNewAttachments(ctx context.Context, id models.TaskID, files []models.FileAttachment) error {
	var savedPaths []string
	err := u.saveAndRegister(ctx, id, files, &savedPaths)
	if err != nil {
		for _, path := range savedPaths {
			if cleanupErr := u.storage.Delete(ctx, path); cleanupErr != nil {
				slog.Warn("could not delete an attachment written before a failure", "task_id", id.String(), "path", path, "cleanup_error", cleanupErr)
			}
		}
	}
	return err
}

func (u *UpdateTask) saveAndRegister(ctx context.Context, id models.TaskID, files []models.FileAttachment, savedPaths *[]string) error {
	stored := make([]models.StoredAttachment, 0, len(files))
	for _, file := range files {
		attachmentUUID, err := u.newUUID()
		if err != nil {
			return err
		}
		attachmentID := attachmentUUID.String()
		path, err := u.storage.Save(ctx, id, attachmentID, file)
		if err != nil {
			return err
		}
		*savedPaths = append(*savedPaths, path)
		stored = append(stored, models.StoredAttachment{
			ID:        attachmentID,
			Name:      file.Name,
			MimeType:  file.MimeType,
			Path:      path,
			SizeBytes: uint64(file.DecodedLen()),
		})
	}
	return u.attachments.InsertMany(ctx, id, stored)
}

// removeAttachments deletes the metadata and, on a best-effort basis, the files of the removed images.
func (u *UpdateTask) removeAttachments(ctx context.Context, id models.TaskID, ids []string) error {
	removed, err := u.attachments.Remove(ctx, id, ids)
	if err != nil {
		return err
	}
	for _, attachment := range removed {
		if deleteErr := u.storage.Delete(ctx, attachment.Path); deleteErr != nil {
			slog.Warn("could not delete the file of a removed attachment", "task_id", id.String(), "path", attachment.Path, "error", deleteErr)
		}
	}
	return nil
}
