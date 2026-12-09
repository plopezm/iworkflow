// Package outbound holds the ports the open_with use cases need from the infrastructure.
package outbound

import (
	"context"

	"iworkflow/internal/modules/open_with/domain/models"
)

// LauncherRepository stores the launchers. Get and Delete return errors.ErrLauncherNotFound for an unknown id;
// List returns the launchers in creation order.
type LauncherRepository interface {
	List(ctx context.Context) ([]models.Launcher, error)
	Get(ctx context.Context, id string) (models.Launcher, error)
	Save(ctx context.Context, launcher models.Launcher) error
	Delete(ctx context.Context, id string) error
}

// WorktreeLookup resolves the worktree directory of a task and its editable projects. Path is the folder of the
// task (the container of a multi-project task). Both return errors.ErrWorktreeNotFound when the task does not
// exist or has no worktree. Projects lists the primary repository and the extra editable projects, never the
// read-only related ones; a single-project task has exactly one.
type WorktreeLookup interface {
	Path(ctx context.Context, taskID string) (string, error)
	Projects(ctx context.Context, taskID string) ([]models.Project, error)
}

// ProcessStarter starts the process of a launch spec detached from the server. It returns once the process
// started, without waiting for it to finish, and wraps failures in errors.ErrLaunchFailed.
type ProcessStarter interface {
	Start(ctx context.Context, spec models.LaunchSpec) error
}

// IDGenerator creates the identifiers of new launchers.
type IDGenerator interface {
	NewID() string
}

// FileBrowser lists a folder of the server. An empty path means the home folder; a path to a file lists its
// folder. Entries come sorted (folders first). It wraps failures in errors.ErrBrowseFailed.
type FileBrowser interface {
	Browse(ctx context.Context, path string) (models.Listing, error)
}

// NativeFilePicker shows the file dialog of the operating system of the server and waits for the answer. It
// returns the chosen path, or an empty path when the user cancelled. It returns errors.ErrNativePickerUnavailable
// when the system has no such dialog.
type NativeFilePicker interface {
	Pick(ctx context.Context) (string, error)
}
