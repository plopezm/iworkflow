//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	"context"

	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// MaxNodeWriteBytes is the largest content a save sends to a node. It is the cap of a local save, so the same file can be
// saved on either side.
const MaxNodeWriteBytes int64 = 2 * 1024 * 1024

// noNodeAccess is the refusal of a node root when no node reader is bound: nothing falls back to this PC.
func noNodeAccess() error {
	return treeerrors.WorkspaceLookup("no hay acceso a los nodos")
}

// writeOnNode saves a file of a node root: the node checks the version and writes, and this PC is never written. The
// path and the size are checked here first, so a bad save never reaches the wire.
func writeOnNode(ctx context.Context, node outbound.RemoteFileWritePort, scope models.ProjectScope, relative string, content string, version string, overwrite string) error {
	if node == nil {
		return noNodeAccess()
	}
	if err := validateNodeFile(relative); err != nil {
		return err
	}
	if int64(len(content)) > MaxNodeWriteBytes {
		return treeerrors.FileTooLarge(relative)
	}
	return node.WriteFile(ctx, scope, relative, content, version, overwrite)
}

// validateNodeFile checks a file path before a node is asked for it, with the checks the local adapters make, so a bad
// path never reaches the wire.
func validateNodeFile(relative string) error {
	if relative == "" {
		return treeerrors.NotAFile("")
	}
	return models.ValidateRelative(relative)
}
