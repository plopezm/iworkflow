//nolint:wrapcheck // Port errors and domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package host

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"iworkflow/internal/core/relayproto"
	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

var _ outbound.NodeFiles = (*RelayRemote)(nil)

// ReadFile reads a text file of a task worktree on the node nodeID (the editor of a remote task). The node confines the file
// to the worktree. A node that cannot be reached is not ready; a node that predates the route needs an update.
func (r *RelayRemote) ReadFile(ctx context.Context, nodeID string, worktree string, rel string) (models.TaskFileContent, error) {
	endpoint, client, err := r.resolve(ctx, nodeID)
	if err != nil {
		return models.TaskFileContent{}, err
	}
	folder, err := r.wirePath(worktree)
	if err != nil {
		return models.TaskFileContent{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	result, err := relayproto.WorktreeRead(callCtx, client, baseURL(endpoint), relayproto.WorktreeFileRequest{Path: folder, File: rel})
	if err != nil {
		return models.TaskFileContent{}, nodeFileError(rel, err)
	}
	return models.TaskFileContent{Path: rel, Content: result.Content}, nil
}

// WriteFile overwrites a text file of a task worktree on the node nodeID. The node checks the version the editor loaded and
// refuses a file that changed since: that is werrors.FileConflict with the version on the node, and nothing is written.
func (r *RelayRemote) WriteFile(ctx context.Context, nodeID string, worktree string, rel string, content string, version string, overwrite string) error {
	endpoint, client, err := r.resolve(ctx, nodeID)
	if err != nil {
		return err
	}
	folder, err := r.wirePath(worktree)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, controlTimeout)
	defer cancel()
	result, err := relayproto.WorktreeWrite(callCtx, client, baseURL(endpoint), relayproto.WorktreeWriteRequest{
		Path:      folder,
		File:      rel,
		Content:   content,
		Version:   version,
		Overwrite: overwrite,
	})
	if err != nil {
		return nodeFileError(rel, err)
	}
	if result.Conflict {
		return werrors.FileConflict(result.Version)
	}
	return nil
}

// nodeFileError maps the failure of a file call on a node to the tasks errors. A node without the route is the one that
// needs an update; a refusal the node means keeps its meaning; anything else is an unreachable node.
func nodeFileError(rel string, err error) error {
	if relayproto.IsRouteMissing(err) {
		return werrors.ErrNodeNeedsUpdate
	}
	var refused *relayproto.RemoteError
	if !errors.As(err, &refused) {
		return fmt.Errorf("%w: el nodo no respondió a leer el fichero: %w", werrors.ErrNodeNotReady, err)
	}
	switch refused.Code {
	case relayproto.CodeInvalidPath, relayproto.CodeOutsideRoots:
		return werrors.InvalidFilePath(rel)
	case relayproto.CodeNotAFile, relayproto.CodeFileTooLarge, relayproto.CodeNotText:
		return werrors.FileNotEditable(rel)
	}
	if refused.Status == http.StatusNotFound {
		return werrors.InvalidFilePath(rel)
	}
	return fmt.Errorf("el nodo no pudo leer o guardar el fichero: %w", err)
}
