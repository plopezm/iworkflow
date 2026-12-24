package models

import (
	"fmt"
	"path/filepath"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// WorkspaceAccess is one workspace a bot may see: its id in the workspaces module and whether the bot may write to it.
// The bot stores the id, never the path. The path is read again on every use, so a moved workspace follows, and a deleted
// one grants nothing.
type WorkspaceAccess struct {
	workspaceID string
	write       bool
}

// NewWorkspaceAccess builds the assignment of one workspace. The id is trimmed; a blank id or one with a NUL byte is refused.
// Write is off unless it is set, so the default is read-only.
func NewWorkspaceAccess(workspaceID string, write bool) (WorkspaceAccess, error) {
	id := strings.TrimSpace(workspaceID)
	if id == "" || strings.ContainsRune(id, 0) {
		return WorkspaceAccess{}, fmt.Errorf("%w: the workspace id is blank or contains a NUL byte", berrors.ErrInvalidWorkspaceAccess)
	}
	return WorkspaceAccess{workspaceID: id, write: write}, nil
}

// WorkspaceID returns the id of the workspace.
func (a WorkspaceAccess) WorkspaceID() string { return a.workspaceID }

// Write reports whether the bot may change files in the workspace (write and edit). Reading is always allowed.
func (a WorkspaceAccess) Write() bool { return a.write }

// GrantedWorkspace is a workspace a bot may see now: its registered name and the real path of its root.
type GrantedWorkspace struct {
	WorkspaceID string
	Name        string
	Path        string
	Write       bool
}

// WorkspacePolicy names the folders no workspace may be: the app data folder, which holds the bots' databases and tokens,
// and the user's home folder.
type WorkspacePolicy struct {
	DataDir string
	Home    string
}

// CheckWorkspacePath reports ErrWorkspaceRefused when path, an absolute clean path, is or contains the data folder or the
// home folder, or lies inside the data folder. A policy that does not name both folders refuses every path.
func CheckWorkspacePath(path string, policy WorkspacePolicy) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsRune(path, 0) {
		return fmt.Errorf("%w: %q is not a clean absolute path", berrors.ErrWorkspaceRefused, path)
	}
	if policy.DataDir == "" || policy.Home == "" || !filepath.IsAbs(policy.DataDir) || !filepath.IsAbs(policy.Home) {
		return fmt.Errorf("%w: the data and home folders are unknown", berrors.ErrWorkspaceRefused)
	}
	dataDir, home := filepath.Clean(policy.DataDir), filepath.Clean(policy.Home)
	switch {
	case within(dataDir, path):
		return fmt.Errorf("%w: %s is inside the app data folder", berrors.ErrWorkspaceRefused, path)
	case within(path, dataDir):
		return fmt.Errorf("%w: %s contains the app data folder", berrors.ErrWorkspaceRefused, path)
	case within(path, home):
		return fmt.Errorf("%w: %s is or contains the home folder", berrors.ErrWorkspaceRefused, path)
	}
	return nil
}

// within reports whether child equals parent or lies under it. Both are clean absolute paths.
func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
