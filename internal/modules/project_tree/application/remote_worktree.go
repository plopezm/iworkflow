//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package application

import (
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
)

// noNodeAccess is the refusal of a node root when no node reader is bound: nothing falls back to this PC.
func noNodeAccess() error {
	return treeerrors.WorkspaceLookup("no hay acceso a los nodos")
}

// validateNodeFile checks a file path before a node is asked for it, with the checks the local adapters make, so a bad
// path never reaches the wire.
func validateNodeFile(relative string) error {
	if relative == "" {
		return treeerrors.NotAFile("")
	}
	return models.ValidateRelative(relative)
}
