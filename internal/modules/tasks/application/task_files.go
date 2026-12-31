//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"
	"strings"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// fileTarget resolves where a file of a task lives: the worktree it is read from and written to, and its path inside
// that worktree. A single-project task has one worktree, and the path is the one given. In a container the first
// segment of the path names the repository (the base of its worktree path), and the file lives inside that
// repository; a segment that the task has no repository for is an invalid path, so nothing is guessed.
func fileTarget(ctx context.Context, lifecycle *TaskLifecycle, task models.Task, rel string) (string, string, error) {
	repos, container, err := lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return "", "", err
	}
	if !container {
		return task.WorktreePath, rel, nil
	}
	folder, inside, found := strings.Cut(rel, "/")
	if !found || inside == "" {
		return "", "", werrors.InvalidFilePath(rel)
	}
	for _, repo := range repos {
		if repo.Folder() == folder {
			return repo.WorktreePath, inside, nil
		}
	}
	return "", "", werrors.InvalidFilePath(rel)
}

// WorktreeCommitter commits the pending changes of a worktree. It is the part of the git port that the
// file editor needs; the full port belongs to slice E and satisfies it.
type WorktreeCommitter interface {
	// CommitAll commits every pending change. It returns false when there was nothing to commit.
	CommitAll(ctx context.Context, path string, message string) (bool, error)
}

// SaveTaskFile overwrites a file in the worktree of an open task and commits the change on its branch.
// It does not coordinate with a running agent: if the agent is mid-run, its own edits and this one end
// up in the same worktree and the next commit picks up both.
//
// A save is checked against the file on disk before anything is written: when the file is not the version the editor
// loaded, the save is refused with a conflict and nothing is written or committed. Only an overwrite that names the
// version now on disk goes through, so a change the user never saw is not replaced.
type SaveTaskFile struct {
	lifecycle *TaskLifecycle
	files     outbound.TaskFile
	committer WorktreeCommitter
}

// NewSaveTaskFile builds the use case.
func NewSaveTaskFile(lifecycle *TaskLifecycle, files outbound.TaskFile, committer WorktreeCommitter) *SaveTaskFile {
	return &SaveTaskFile{lifecycle: lifecycle, files: files, committer: committer}
}

// Execute writes the file and commits it. version is the version of the file the editor loaded; overwrite, when set,
// is the version on disk the user chose to replace. It returns whether a commit was created.
func (u *SaveTaskFile) Execute(ctx context.Context, id models.TaskID, rel string, content string, version string, overwrite string) (bool, error) {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return false, err
	}
	if !task.Status.HasWorktree() {
		return false, invalidState("guardar ficheros", task.Status)
	}
	root, inside, err := fileTarget(ctx, u.lifecycle, task, rel)
	if err != nil {
		return false, err
	}
	current, err := u.files.Read(ctx, root, inside)
	if err != nil {
		return false, err
	}
	// A file that already holds the content being saved is a retry after a commit that failed: the change is on disk, so
	// the save goes on and commits it instead of reporting a conflict with its own draft.
	if current.Content != content {
		if err := checkFileVersion(models.FileVersion(current.Content), version, overwrite); err != nil {
			return false, err
		}
	}
	if err := u.files.Write(ctx, root, inside, content); err != nil {
		return false, err
	}
	// The commit lands in the repository of the file, so the other repositories of the task are untouched.
	return u.committer.CommitAll(ctx, root, "edit "+inside+" from diff view")
}

// checkFileVersion refuses a save when the file on disk (current) is not the version the editor loaded, unless the user
// chose to overwrite exactly that version. A save without a loaded version cannot prove the file is unchanged, so it is
// refused as well.
func checkFileVersion(current string, loaded string, overwrite string) error {
	if current == loaded || (overwrite != "" && overwrite == current) {
		return nil
	}
	return werrors.FileConflict(current)
}

// GetTaskFile reads a file from the worktree of an open task.
type GetTaskFile struct {
	lifecycle *TaskLifecycle
	files     outbound.TaskFile
}

// NewGetTaskFile builds the use case.
func NewGetTaskFile(lifecycle *TaskLifecycle, files outbound.TaskFile) *GetTaskFile {
	return &GetTaskFile{lifecycle: lifecycle, files: files}
}

// Execute reads the file.
func (u *GetTaskFile) Execute(ctx context.Context, id models.TaskID, rel string) (models.TaskFileContent, error) {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		return models.TaskFileContent{}, err
	}
	if !task.Status.HasWorktree() {
		return models.TaskFileContent{}, invalidState("leer ficheros", task.Status)
	}
	root, inside, err := fileTarget(ctx, u.lifecycle, task, rel)
	if err != nil {
		return models.TaskFileContent{}, err
	}
	return u.files.Read(ctx, root, inside)
}
