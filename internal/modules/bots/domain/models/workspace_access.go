package models

import (
	"fmt"
	"path/filepath"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

// WorkspaceAccess is one workspace a bot may see: its id in the workspaces module, whether the bot may write to it, and the
// real path the workspace had when the user assigned it. A grant needs the workspace to still resolve to that exact path on
// every use: a folder replaced by a link, moved or deleted grants nothing until the user assigns it again. An assignment with no
// recorded path (one made before the path was recorded) grants nothing.
type WorkspaceAccess struct {
	workspaceID string
	write       bool
	realPath    string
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

// RealPath returns the real path the workspace had when it was assigned, or "" when none was recorded.
func (a WorkspaceAccess) RealPath() string { return a.realPath }

// BoundTo returns the assignment with the real path of its workspace recorded. The path must be a clean absolute path with no
// NUL byte, which is what the workspace resolves to when it is assigned. An empty path is refused: that is the state of an
// assignment that was never bound.
func (a WorkspaceAccess) BoundTo(realPath string) (WorkspaceAccess, error) {
	if !filepath.IsAbs(realPath) || filepath.Clean(realPath) != realPath || strings.ContainsRune(realPath, 0) {
		return WorkspaceAccess{}, fmt.Errorf("%w: %q is not a clean absolute real path", berrors.ErrInvalidWorkspaceAccess, realPath)
	}
	a.realPath = realPath
	return a, nil
}

// GrantedWorkspace is a workspace a bot may see now: its registered name and the real path of its root. Inside says the
// workspace is the bot's own directory or lies inside it: the bot then has full access there, whatever its mode.
type GrantedWorkspace struct {
	WorkspaceID string
	Name        string
	Path        string
	Write       bool
	Inside      bool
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

// CheckBotFolder reports ErrInvalidBot when real, the real path of a bot's directory, is or contains the data folder or lies
// inside it: the bot's tools would then sit next to the bots' databases and tokens. Both paths are clean and absolute, and
// the data folder is read through its links.
func CheckBotFolder(real string, dataDir string) error {
	if !filepath.IsAbs(real) || dataDir == "" || !filepath.IsAbs(dataDir) {
		return FolderRefusal{Reason: FolderUnknownData}
	}
	data := filepath.Clean(dataDir)
	switch {
	case within(data, real):
		return FolderRefusal{Reason: FolderInsideData, Path: real}
	case within(real, data):
		return FolderRefusal{Reason: FolderContainsData, Path: real}
	}
	return nil
}

// FolderReason says why a folder may not be a bot's directory. Its value is a code the screens translate.
type FolderReason string

const (
	// FolderUnknownData means the app data folder is not known, so no folder can be judged.
	FolderUnknownData FolderReason = "unknown_data"
	// FolderInsideData means the folder lies inside the app data folder.
	FolderInsideData FolderReason = "inside_data"
	// FolderContainsData means the folder contains the app data folder.
	FolderContainsData FolderReason = "contains_data"
	// FolderUnresolved means the real path of the folder cannot be read.
	FolderUnresolved FolderReason = "unresolved"
)

// FolderRefusal is a folder refused as a bot's directory: Reason says why and Path is the folder. It is an invalid bot. Its text
// is the one the logs read; the screens say the reason in the language of the request.
type FolderRefusal struct {
	Reason FolderReason
	Path   string
	// Cause is the error behind an unresolved folder, if any.
	Cause error
}

// Error is the English text of the refusal, for the logs.
func (e FolderRefusal) Error() string {
	switch e.Reason {
	case FolderInsideData:
		return fmt.Sprintf("%s: the bot's directory %s is inside the app data folder", berrors.ErrInvalidBot, e.Path)
	case FolderContainsData:
		return fmt.Sprintf("%s: the bot's directory %s contains the app data folder", berrors.ErrInvalidBot, e.Path)
	case FolderUnresolved:
		return fmt.Sprintf("%s: the bot's directory %s cannot be resolved: %v", berrors.ErrInvalidBot, e.Path, e.Cause)
	}
	return fmt.Sprintf("%s: the data folder is unknown", berrors.ErrInvalidBot)
}

// Is reports the refusal as an invalid bot.
func (e FolderRefusal) Is(target error) bool { return target == berrors.ErrInvalidBot }

// Unwrap returns the error behind an unresolved folder.
func (e FolderRefusal) Unwrap() error { return e.Cause }

// within reports whether child equals parent or lies under it. Both are clean absolute paths.
func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
