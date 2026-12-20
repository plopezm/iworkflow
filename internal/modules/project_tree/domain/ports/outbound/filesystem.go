package outbound

import (
	"context"

	"iworkflow/internal/modules/project_tree/domain/models"
)

// DirectoryReaderPort lists the filesystem. Every method is confined to the root it receives.
type DirectoryReaderPort interface {
	// List lists one directory level of relative (empty means the root).
	List(ctx context.Context, root string, relative string) (models.DirectoryContents, error)
}

// RemoteDirectoryReaderPort lists one directory level of a root that lives on an irelay node (a task that runs there). The
// scope names the task; the composition root binds the port to the tasks module, which knows the node. The local
// DirectoryReaderPort is never called for such a root.
type RemoteDirectoryReaderPort interface {
	// List lists one level of relative (empty means the root of the task's worktree on its node).
	List(ctx context.Context, scope models.ProjectScope, relative string) (models.DirectoryContents, error)
}

// FileStorePort reads and overwrites text files. Every method is confined to the root it receives.
type FileStorePort interface {
	// Read returns the UTF-8 text file at relative.
	Read(ctx context.Context, root string, relative string) (models.ProjectFile, error)
	// Write overwrites the existing text file at relative.
	Write(ctx context.Context, root string, relative string, content string) error
}

// ImageReaderPort reads image files. Every method is confined to the root it receives.
type ImageReaderPort interface {
	// CheckImage reports why the image at relative cannot be shown (missing, not a file, too large, outside the
	// root, not an image), without reading its bytes.
	CheckImage(ctx context.Context, root string, relative string) error
	// ReadImage returns the bytes of the image at relative.
	ReadImage(ctx context.Context, root string, relative string) (models.ProjectImage, error)
}
