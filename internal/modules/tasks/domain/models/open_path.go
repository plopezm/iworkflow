package models

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
)

// positionSuffix is the :line or :line:col that an editor-style reference ends with.
var positionSuffix = regexp.MustCompile(`:\d+(?::\d+)?$`)

// positionLine captures the line of a :line or :line:col suffix.
var positionLine = regexp.MustCompile(`:(\d+)(?::\d+)?$`)

// OpenPathLine returns the line that a chat path points to with its :line suffix, or 0 when it names none or the line is
// not a positive number.
func OpenPathLine(raw string) int {
	match := positionLine.FindStringSubmatch(strings.TrimSpace(raw))
	if match == nil {
		return 0
	}
	line, err := strconv.Atoi(match[1])
	if err != nil || line < 1 {
		return 0
	}
	return line
}

// TaskFileLink is a file that the file panel of a task can show for a path of the chat. WorkspaceID is the related
// workspace that holds the file; it is empty for the worktree of the task. Path is the path of the file inside that
// project, with forward slashes, as the panel names it; Line is the line to go to, or 0 for the top.
type TaskFileLink struct {
	WorkspaceID string
	Path        string
	Line        int
}

// launchableExtensions are the files that run when the system opens them. They are never opened from the chat, in any
// operating system: a path written by an agent must not become a way to execute code.
var launchableExtensions = map[string]struct{}{
	".exe": {}, ".com": {}, ".bat": {}, ".cmd": {}, ".msi": {}, ".scr": {}, ".pif": {}, ".lnk": {}, ".url": {},
	".ps1": {}, ".psm1": {}, ".vbs": {}, ".vbe": {}, ".js": {}, ".jse": {}, ".wsf": {}, ".wsh": {}, ".hta": {},
	".reg": {}, ".jar": {}, ".app": {}, ".command": {}, ".desktop": {}, ".sh": {}, ".bash": {}, ".zsh": {},
	".fish": {}, ".run": {}, ".appimage": {}, ".workflow": {}, ".scpt": {}, ".action": {}, ".dll": {}, ".cpl": {},
}

// ResolveOpenPath turns a path written in the chat into the absolute path to open. It drops a trailing :line:col,
// expands a leading ~ with home and resolves a relative path against the worktree of the task. A path that is not
// absolute needs a worktree.
func ResolveOpenPath(raw string, worktree string, home string) (string, error) {
	path := strings.TrimSpace(raw)
	if path == "" || strings.ContainsRune(path, 0) {
		return "", werrors.ErrOpenPathInvalid
	}
	path = positionSuffix.ReplaceAllString(path, "")
	switch {
	case path == "~":
		path = home
	case strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`):
		path = filepath.Join(home, filepath.FromSlash(strings.ReplaceAll(path[2:], `\`, "/")))
	}
	if path == "" {
		return "", werrors.ErrOpenPathInvalid
	}
	if !filepath.IsAbs(path) {
		if worktree == "" {
			return "", werrors.ErrOpenPathInvalid
		}
		path = filepath.Join(worktree, path)
	}
	path = filepath.Clean(path)
	if _, blocked := launchableExtensions[strings.ToLower(filepath.Ext(path))]; blocked {
		return "", werrors.ErrOpenPathBlocked
	}
	return path, nil
}

// IsRelativeOpenPath reports whether ResolveOpenPath resolves a chat path against a worktree: once trimmed and without a
// trailing :line:col, it is neither a ~ path nor absolute. An empty path is not relative.
func IsRelativeOpenPath(raw string) bool {
	path := positionSuffix.ReplaceAllString(strings.TrimSpace(raw), "")
	if path == "" || isHomeOpenPath(path) {
		return false
	}
	return !filepath.IsAbs(path)
}

// isHomeOpenPath reports whether a chat path starts from the home folder: "~", or a path under "~/" or "~\\".
func isHomeOpenPath(path string) bool {
	return path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`)
}

// MaxPreviewImageBytes bounds the size of an image that the chat previews in the page.
const MaxPreviewImageBytes int64 = 20 << 20

// previewImageTypes are the images the page can preview, by extension. SVG is left out on purpose: it can carry scripts.
var previewImageTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
}

// PreviewImage is an image of the disk that the chat shows in the page.
type PreviewImage struct {
	ContentType string
	Data        []byte
}

// ResolvePreviewImage resolves a path of the chat like ResolveOpenPath and returns, with it, the content type of the
// image. A path that is not one of the previewable image kinds is ErrOpenPathBlocked.
func ResolvePreviewImage(raw string, worktree string, home string) (string, string, error) {
	path, err := ResolveOpenPath(raw, worktree, home)
	if err != nil {
		return "", "", err
	}
	contentType, ok := previewImageTypes[strings.ToLower(filepath.Ext(path))]
	if !ok {
		return "", "", werrors.ErrOpenPathBlocked
	}
	return path, contentType, nil
}
