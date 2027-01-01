//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// WriteProjectFile saves the edited content of one text file of a workspace or task project.
//
// A save is checked against the file on disk before anything is written: when the file is not the version the editor
// loaded, the save is refused with a conflict and the file keeps the change it got. Only an overwrite that names the
// version now on disk goes through, so a change the user never saw is not replaced.
type WriteProjectFile struct {
	roots   outbound.WorkspaceRootPort
	files   outbound.FileStorePort
	node    outbound.RemoteFileWritePort
	changes outbound.ProjectChanges
}

// NewWriteProjectFile builds the use case. node saves the files of a root that lives on an irelay node; it may be nil when
// no node is reachable, and then such a root fails.
func NewWriteProjectFile(roots outbound.WorkspaceRootPort, files outbound.FileStorePort, node outbound.RemoteFileWritePort) *WriteProjectFile {
	return &WriteProjectFile{roots: roots, files: files, node: node}
}

// SetChanges makes the use case tell changes after each save of a local root. Without it nothing is told.
func (u *WriteProjectFile) SetChanges(changes outbound.ProjectChanges) {
	u.changes = changes
}

// Execute resolves the project root, checks the file against the version the editor loaded, then overwrites relative
// with content. version is the version of the file the editor loaded; overwrite, when set, is the version on disk the
// user chose to replace.
func (u *WriteProjectFile) Execute(ctx context.Context, scope models.ProjectScope, relative string, content string, version string, overwrite string) error {
	root, err := u.roots.Resolve(ctx, scope)
	if err != nil {
		return err
	}
	if root.NodeID != "" {
		return writeOnNode(ctx, u.node, scope, relative, content, version, overwrite)
	}
	current, err := u.files.Read(ctx, root.Path, relative)
	if err != nil {
		return err
	}
	if err := checkFileVersion(models.FileVersion(current.Content), version, overwrite); err != nil {
		return err
	}
	if err := u.files.Write(ctx, root.Path, relative, content); err != nil {
		return err
	}
	if u.changes != nil {
		u.changes.Changed(root.Path)
	}
	return nil
}

// checkFileVersion refuses a save when the file on disk (current) is not the version the editor loaded, unless the user
// chose to overwrite exactly that version. A save without a loaded version cannot prove the file is unchanged, so it is
// refused as well.
func checkFileVersion(current string, loaded string, overwrite string) error {
	if current == loaded || (overwrite != "" && overwrite == current) {
		return nil
	}
	return treeerrors.FileConflict(current)
}
