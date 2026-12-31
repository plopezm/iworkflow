package application

import (
	"context"
	"log/slog"
	"strings"

	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// RelatedLaunch is what a launch gets from the related projects of its task: the section of the prompt that
// describes them, and the folders the agent may read.
type RelatedLaunch struct {
	PromptSection string
	AddDirs       []string
}

// PrepareRelatedLaunch builds the launch context of a task: its related projects and the folder of its attachments. It
// never fails: a task whose related projects or attachments cannot be read starts without them, so the error is only
// logged.
type PrepareRelatedLaunch struct {
	listRelated *ListTaskRelatedProjects
	probe       outbound.RelatedProjectProbe
	// attachments and storage give the folder of the files attached to a task. Nil, the default, gives no folder.
	attachments outbound.TaskAttachmentRepository
	storage     outbound.AttachmentStorage
}

// SetAttachments makes every launch of a task (start, resume, new session) allow the folder of its attachments when the
// task has a file that is not an image.
func (u *PrepareRelatedLaunch) SetAttachments(attachments outbound.TaskAttachmentRepository, storage outbound.AttachmentStorage) {
	u.attachments = attachments
	u.storage = storage
}

// NewPrepareRelatedLaunch builds the use case over the list of related projects and the probe of their tools.
func NewPrepareRelatedLaunch(listRelated *ListTaskRelatedProjects, probe outbound.RelatedProjectProbe) *PrepareRelatedLaunch {
	return &PrepareRelatedLaunch{listRelated: listRelated, probe: probe}
}

// Execute returns the launch context of the task: the related projects, and the folder of its attachments when it has a
// file that is not an image. A task without them, or whose lists cannot be read, gets the parts it can read.
func (u *PrepareRelatedLaunch) Execute(ctx context.Context, id models.TaskID) RelatedLaunch {
	launch := u.relatedLaunch(ctx, id)
	launch.AddDirs = append(launch.AddDirs, u.attachedFolder(ctx, id)...)
	return launch
}

// attachedFolder is the folder of the files of the task, or none. A failure is logged and gives none, as an unreadable
// list of related projects does.
func (u *PrepareRelatedLaunch) attachedFolder(ctx context.Context, id models.TaskID) []string {
	if u.attachments == nil {
		return nil
	}
	dirs, err := attachedFolderDirs(ctx, u.attachments, u.storage, id)
	if err != nil {
		slog.Warn("could not read the attachments of the task; the agent gets no attachments folder", "task_id", id.String(), "error", err)
		return nil
	}
	return dirs
}

// relatedLaunch is the launch context of the related projects of the task.
func (u *PrepareRelatedLaunch) relatedLaunch(ctx context.Context, id models.TaskID) RelatedLaunch {
	listed, err := u.listRelated.Execute(ctx, id)
	if err != nil {
		slog.Warn("could not read the related projects; the task starts without them", "task_id", id.String(), "error", err)
		return RelatedLaunch{}
	}
	refs := withPath(id, listed)
	if len(refs) == 0 {
		return RelatedLaunch{}
	}
	labels := models.RelatedProjectLabels(refs)
	projects := make([]models.RelatedProject, 0, len(refs))
	addDirs := make([]string, 0, len(refs))
	for index, ref := range refs {
		projects = append(projects, models.RelatedProject{
			Ref:          ref,
			Label:        labels[index],
			HasCodegraph: u.probe.HasCodegraph(ctx, ref.Path),
		})
		addDirs = append(addDirs, ref.Path)
	}
	return RelatedLaunch{
		PromptSection: models.RelatedProjectsPrompt(projects, u.probe.EngramAvailable(ctx)),
		AddDirs:       addDirs,
	}
}

// HasRelated reports whether a launch of the task would describe a related project: one that can be read and has a folder.
// A launch on a node cannot take them, so the start asks before it claims the task. An error means the list could not be read.
func (u *PrepareRelatedLaunch) HasRelated(ctx context.Context, id models.TaskID) (bool, error) {
	listed, err := u.listRelated.Execute(ctx, id)
	if err != nil {
		return false, err
	}
	return len(withPath(id, listed)) > 0, nil
}

// withPath keeps the projects that have a folder. A blank path would be an empty --add-dir value and a dead end in
// the prompt, so such a project is left out with a warning.
func withPath(id models.TaskID, refs []models.WorkspaceRef) []models.WorkspaceRef {
	kept := make([]models.WorkspaceRef, 0, len(refs))
	for _, ref := range refs {
		if strings.TrimSpace(ref.Path) == "" {
			slog.Warn("a related project has no path; the task starts without it", "task_id", id.String(), "workspace_id", ref.ID)
			continue
		}
		kept = append(kept, ref)
	}
	return kept
}
