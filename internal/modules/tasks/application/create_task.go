//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"log/slog"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/inbound"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// WorktreeLayout is the part of the worktree port creation needs: where a task's worktree folder goes.
// Consumer-side: the full git port (slice E) satisfies it.
type WorktreeLayout interface {
	WorktreePath(workspaceName string, dirName string) string
}

// CreateTask creates a task in backlog (no worktree, no agent). When StartNow is set it delegates to the
// start use case. If the start fails, the task still exists in backlog and the error comes back in StartError.
type CreateTask struct {
	lifecycle       *TaskLifecycle
	worktrees       WorktreeLayout
	startTask       inbound.StartTaskUseCase
	attachments     outbound.TaskAttachmentRepository
	relatedProjects outbound.TaskRelatedProjectRepository
	storage         outbound.AttachmentStorage
	newUUID         UUIDGenerator
	clock           Clock
	// projects stores the additional editable projects. Nil means the task cannot have any.
	projects outbound.TaskProjectRepository
	// nodes tells which irelay nodes a task may run on. Nil means there are none: a task that names a node is refused.
	nodes outbound.NodeCatalog
}

// SetNodeCatalog sets the catalog of the irelay nodes a task may run on.
func (u *CreateTask) SetNodeCatalog(nodes outbound.NodeCatalog) {
	u.nodes = nodes
}

// SetTaskProjects sets the store of the additional editable projects of a task.
func (u *CreateTask) SetTaskProjects(projects outbound.TaskProjectRepository) {
	u.projects = projects
}

// NewCreateTask builds the use case. A task created without a view mode follows the default agent mode of the user.
func NewCreateTask(
	lifecycle *TaskLifecycle,
	worktrees WorktreeLayout,
	startTask inbound.StartTaskUseCase,
	attachments outbound.TaskAttachmentRepository,
	relatedProjects outbound.TaskRelatedProjectRepository,
	storage outbound.AttachmentStorage,
	newUUID UUIDGenerator,
	clock Clock,
) *CreateTask {
	return &CreateTask{
		lifecycle:       lifecycle,
		worktrees:       worktrees,
		startTask:       startTask,
		attachments:     attachments,
		relatedProjects: relatedProjects,
		storage:         storage,
		newUUID:         newUUID,
		clock:           clock,
	}
}

// Execute validates the input, stores the task and its images, and optionally starts it.
func (u *CreateTask) Execute(ctx context.Context, input models.NewTask) (models.CreatedTask, error) {
	validated, err := input.Validated()
	if err != nil {
		return models.CreatedTask{}, err
	}
	workspace, err := u.lifecycle.Workspace(ctx, validated.WorkspaceID)
	if err != nil {
		return models.CreatedTask{}, err
	}
	// Read-only check before any write: an unknown related workspace stores no task row at all.
	if err := ensureWorkspacesExist(ctx, u.lifecycle, validated.RelatedProjectIDs); err != nil {
		return models.CreatedTask{}, err
	}
	if err := ensureWorkspacesExist(ctx, u.lifecycle, projectIDs(validated.Projects)); err != nil {
		return models.CreatedTask{}, err
	}
	if len(validated.Projects) > 0 && u.projects == nil {
		return models.CreatedTask{}, werrors.InvalidTaskProject("los proyectos adicionales no están disponibles")
	}
	// Read-only check before any write: a node that is not available stores no task row at all.
	if err := ensureNodeAvailable(ctx, u.nodes, validated.NodeID); err != nil {
		return models.CreatedTask{}, err
	}
	taskUUID, err := u.newUUID()
	if err != nil {
		return models.CreatedTask{}, err
	}
	unique, err := u.newUUID()
	if err != nil {
		return models.CreatedTask{}, err
	}
	id := models.TaskIDFromUUID(taskUUID)
	baseBranch := workspace.BaseBranch
	if validated.BaseBranch != nil {
		baseBranch = *validated.BaseBranch
	}
	now := u.clock()
	task := models.Task{
		ID:          id,
		WorkspaceID: workspace.ID,
		Title:       validated.Title,
		Prompt:      validated.Prompt,
		Branch:      models.BranchName(validated.Title, unique),
		BaseBranch:  baseBranch,
		WorktreePath: u.worktrees.WorktreePath(
			models.WorkspaceDirName(workspace.Name, workspace.ID),
			models.WorktreeDirName(validated.Title, unique),
		),
		Status:    models.StatusBacklog,
		Priority:  validated.Priority,
		Limits:    validated.Limits,
		Agent:     validated.Agent,
		ViewMode:  validated.ViewMode,
		NodeID:    validated.NodeID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := u.lifecycle.Repository().Insert(ctx, task); err != nil {
		return models.CreatedTask{}, err
	}
	if err := u.relatedProjects.Replace(ctx, id, validated.RelatedProjectIDs); err != nil {
		if _, cleanupErr := u.lifecycle.Repository().DeleteIfBacklog(ctx, id); cleanupErr != nil {
			slog.Warn("could not delete the task after its related projects failed to save", "task_id", id.String(), "cleanup_error", cleanupErr, "save_error", err)
		}
		return models.CreatedTask{}, err
	}
	if len(validated.Projects) > 0 {
		if err := u.projects.Replace(ctx, id, validated.Projects); err != nil {
			if _, cleanupErr := u.lifecycle.Repository().DeleteIfBacklog(ctx, id); cleanupErr != nil {
				slog.Warn("could not delete the task after its projects failed to save", "task_id", id.String(), "cleanup_error", cleanupErr, "save_error", err)
			}
			return models.CreatedTask{}, err
		}
	}
	if len(validated.Attachments) > 0 {
		if err := u.storeAttachments(ctx, id, validated.Attachments); err != nil {
			if _, cleanupErr := u.lifecycle.Repository().DeleteIfBacklog(ctx, id); cleanupErr != nil {
				slog.Warn("could not delete the task after its attachments failed to save", "task_id", id.String(), "cleanup_error", cleanupErr, "save_error", err)
			}
			return models.CreatedTask{}, err
		}
	}
	if err := u.lifecycle.Transition(ctx, id, models.StatusBacklog, nil); err != nil {
		return models.CreatedTask{}, err
	}
	if !validated.StartNow {
		return models.CreatedTask{Task: task}, nil
	}
	started, startErr := u.startTask.Start(ctx, id)
	if startErr != nil {
		return models.CreatedTask{Task: task, StartError: startErr}, nil
	}
	return models.CreatedTask{Task: started}, nil
}

// storeAttachments writes the files first and then their metadata. When anything fails, the files written
// by this call are removed with the task folder.
func (u *CreateTask) storeAttachments(ctx context.Context, id models.TaskID, files []models.FileAttachment) error {
	err := u.saveAndRegister(ctx, id, files)
	if err != nil {
		if cleanupErr := u.storage.DeleteTaskDir(ctx, id); cleanupErr != nil {
			slog.Warn("could not delete the attachments written before a failure", "task_id", id.String(), "cleanup_error", cleanupErr)
		}
	}
	return err
}

func (u *CreateTask) saveAndRegister(ctx context.Context, id models.TaskID, files []models.FileAttachment) error {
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

// projectIDs returns the workspace ids of the projects.
func projectIDs(projects []models.TaskProject) []string {
	ids := make([]string, 0, len(projects))
	for _, project := range projects {
		ids = append(ids, project.WorkspaceID)
	}
	return ids
}
