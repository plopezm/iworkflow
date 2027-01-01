package irelay

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"iworkflow/internal/core/relayproto"
)

// maxWriteRequestBytes bounds one write request body. JSON escapes up to six bytes a byte, so a file at the cap fits.
const maxWriteRequestBytes int64 = 16 << 20

// The write route of a task worktree. It overwrites one existing text file with the same checks a local save makes: the
// file on disk must still be the version the editor loaded, or the version the user chose to overwrite. A refused write
// changes nothing; a conflict is answered with the version on disk and nothing is written.

// worktreeWrite answers one write of a task worktree.
func (h *GitHandler) worktreeWrite(w http.ResponseWriter, r *http.Request) {
	result, err := h.write(r)
	h.answer(w, r, result, err)
}

// write checks the request, then replaces the file when its version matches. Every refusal happens before the file is
// touched.
func (h *GitHandler) write(r *http.Request) (relayproto.WorktreeWriteResult, error) {
	var req relayproto.WorktreeWriteRequest
	if err := decodeWriteRequest(r, &req); err != nil {
		return relayproto.WorktreeWriteResult{}, err
	}
	if int64(len(req.Content)) > relayproto.MaxWriteFileBytes {
		return relayproto.WorktreeWriteResult{}, newAPIError(http.StatusRequestEntityTooLarge, relayproto.CodeFileTooLarge, "the file is over %d bytes", relayproto.MaxWriteFileBytes)
	}
	// The path is refused by its words first: git's own metadata is never written, whether or not the name exists.
	if hasGitComponent(req.File) {
		return relayproto.WorktreeWriteResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "%s names git's own metadata", req.File)
	}
	target, info, err := h.worktreeFile(req.Path, req.File)
	if err != nil {
		return relayproto.WorktreeWriteResult{}, err
	}
	folder, err := h.worktreeFolder(req.Path)
	if err != nil {
		return relayproto.WorktreeWriteResult{}, err
	}
	// A link inside the worktree may point at git's metadata: the resolved path is checked as well.
	inside, err := filepath.Rel(folder, target)
	if err != nil {
		return relayproto.WorktreeWriteResult{}, fmt.Errorf("resolve %s in the worktree: %w", req.File, err)
	}
	if hasGitComponent(filepath.ToSlash(inside)) {
		return relayproto.WorktreeWriteResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "%s resolves to git's own metadata", req.File)
	}
	if info.Size() > relayproto.MaxWriteFileBytes {
		return relayproto.WorktreeWriteResult{}, newAPIError(http.StatusRequestEntityTooLarge, relayproto.CodeFileTooLarge, "the file is over %d bytes", relayproto.MaxWriteFileBytes)
	}
	current, err := readCapped(target, relayproto.MaxWriteFileBytes)
	if err != nil {
		return relayproto.WorktreeWriteResult{}, err
	}
	// A file that already holds the content being saved is a retry of a save whose commit failed: the change is on disk, so
	// nothing is written again and the save goes on to its commit.
	if string(current) == req.Content {
		return relayproto.WorktreeWriteResult{}, nil
	}
	version := relayproto.FileVersion(string(current))
	if !versionMatches(version, req.Version, req.Overwrite) {
		return relayproto.WorktreeWriteResult{Conflict: true, Version: version}, nil
	}
	if err := replaceFile(target, req.Content, info.Mode().Perm()); err != nil {
		return relayproto.WorktreeWriteResult{}, err
	}
	return relayproto.WorktreeWriteResult{}, nil
}

// versionMatches reports whether a save may replace the file whose digest is current. It is the rule of a local save: the
// file must be the version the editor loaded, or exactly the version the user chose to overwrite. A save without a loaded
// version cannot prove the file is unchanged, so it never matches the loaded side.
func versionMatches(current string, loaded string, overwrite string) bool {
	return current == loaded || (overwrite != "" && overwrite == current)
}

// hasGitComponent reports whether one segment of rel is the name of git's metadata folder or file. Comparison ignores case,
// because a case-insensitive filesystem reaches .git under any spelling.
func hasGitComponent(rel string) bool {
	for _, segment := range strings.Split(rel, "/") {
		if strings.EqualFold(segment, ".git") {
			return true
		}
	}
	return false
}

// replaceFile overwrites target with content through a temporary file in the same folder, renamed over the target, so a
// reader sees the old file or the new one and never a partial write. The mode of the file is kept.
func replaceFile(target string, content string, mode fs.FileMode) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".tmp-edit-*")
	if err != nil {
		return fmt.Errorf("create the temporary file of %s: %w", target, err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName) //nolint:errcheck // gone after the rename; nothing to do when it is already removed
	}()
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close() //nolint:errcheck // the write failed first
		return fmt.Errorf("write the temporary file of %s: %w", target, err)
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close() //nolint:errcheck // the chmod failed first
		return fmt.Errorf("set the mode of %s: %w", target, err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close() //nolint:errcheck // the sync failed first
		return fmt.Errorf("sync the temporary file of %s: %w", target, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close the temporary file of %s: %w", target, err)
	}
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("replace %s: %w", target, err)
	}
	return nil
}

// decodeWriteRequest reads a write request. Its body is larger than the 64 KiB of the other git routes, because a file at
// the cap travels as JSON, where some bytes take six characters.
func decodeWriteRequest(r *http.Request, dst any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxWriteRequestBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "malformed request: %v", err).withCause(err)
	}
	return nil
}
