package irelay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"iworkflow/internal/core/relayproto"
)

// The read routes of a task worktree. Each one resolves the worktree through the roots and confines every file to it
// after symlinks, the same way the tree route does, so the master reads a remote task the way it reads a local one
// without the node ever following a link out of the worktree.

// binarySniffBytes is how much of a file a content search checks for a NUL byte, as ripgrep does.
const binarySniffBytes int = 8000

// worktreeFolder resolves a task worktree of this node: a worktree inside the roots that git knows, never the root or the
// reserved cache.
func (h *GitHandler) worktreeFolder(rel string) (string, error) {
	folder, err := h.worktreeTarget(rel)
	if err != nil {
		return "", err
	}
	if !isWorktreeFolder(folder) {
		return "", newAPIError(http.StatusNotFound, relayproto.CodeInvalidPath, "%s is not a worktree of this node", rel)
	}
	return folder, nil
}

// worktreeFile resolves a file of the worktree at path: the file must name a regular file that exists, inside the
// worktree once symlinks are resolved. A link that leaves the worktree is refused, never followed.
func (h *GitHandler) worktreeFile(path string, file string) (string, fs.FileInfo, error) {
	if file == "" || file == "." {
		return "", nil, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "the path names no file")
	}
	if err := validateRel(file); err != nil {
		return "", nil, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "the file is not a valid workspace path").withCause(err)
	}
	folder, err := h.worktreeFolder(path)
	if err != nil {
		return "", nil, err
	}
	target, err := h.roots.Resolve(path + "/" + file)
	if err != nil {
		return "", nil, mapResolveError(err)
	}
	if !within(folder, target) {
		return "", nil, newAPIError(http.StatusForbidden, relayproto.CodeOutsideRoots, "%s is outside the task worktree", file)
	}
	info, err := os.Stat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, newAPIError(http.StatusNotFound, relayproto.CodeNotFound, "%s does not exist in the worktree", file)
	}
	if err != nil {
		return "", nil, fmt.Errorf("inspect the file %s: %w", target, err)
	}
	if !info.Mode().IsRegular() {
		return "", nil, newAPIError(http.StatusBadRequest, relayproto.CodeNotAFile, "%s is not a file", file)
	}
	return target, info, nil
}

// readCapped reads the file at target and refuses it when it is over limit: one byte past the limit is read, so a file
// that grew after its size was checked is refused as well.
func readCapped(target string, limit int64) ([]byte, error) {
	file, err := os.Open(target)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", target, err)
	}
	defer file.Close() //nolint:errcheck // read-only file
	content, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", target, err)
	}
	if int64(len(content)) > limit {
		return nil, newAPIError(http.StatusRequestEntityTooLarge, relayproto.CodeFileTooLarge, "the file is over %d bytes", limit)
	}
	return content, nil
}

// worktreeRead answers one text file of a task worktree.
func (h *GitHandler) worktreeRead(w http.ResponseWriter, r *http.Request) {
	result, err := h.read(r)
	h.answer(w, r, result, err)
}

// read returns the UTF-8 content of one file, refusing a file over the cap and content that is not text.
func (h *GitHandler) read(r *http.Request) (relayproto.WorktreeFileResult, error) {
	var req relayproto.WorktreeFileRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.WorktreeFileResult{}, err
	}
	target, info, err := h.worktreeFile(req.Path, req.File)
	if err != nil {
		return relayproto.WorktreeFileResult{}, err
	}
	if info.Size() > relayproto.MaxReadFileBytes {
		return relayproto.WorktreeFileResult{}, newAPIError(http.StatusRequestEntityTooLarge, relayproto.CodeFileTooLarge, "the file is over %d bytes", relayproto.MaxReadFileBytes)
	}
	content, err := readCapped(target, relayproto.MaxReadFileBytes)
	if err != nil {
		return relayproto.WorktreeFileResult{}, err
	}
	if !utf8.Valid(content) {
		return relayproto.WorktreeFileResult{}, newAPIError(http.StatusUnprocessableEntity, relayproto.CodeNotText, "%s is not UTF-8 text", req.File)
	}
	return relayproto.WorktreeFileResult{Content: string(content)}, nil
}

// worktreeBase answers the HEAD content of one file of a task worktree.
func (h *GitHandler) worktreeBase(w http.ResponseWriter, r *http.Request) {
	result, err := h.base(r)
	h.answer(w, r, result, err)
}

// base returns the committed version of one file. A path HEAD does not hold has no baseline, which is not an error; any
// other failure of git is one.
func (h *GitHandler) base(r *http.Request) (relayproto.WorktreeBaseResult, error) {
	var req relayproto.WorktreeFileRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.WorktreeBaseResult{}, err
	}
	if req.File == "" || req.File == "." {
		return relayproto.WorktreeBaseResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "the path names no file")
	}
	if err := validateRel(req.File); err != nil {
		return relayproto.WorktreeBaseResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "the file is not a valid workspace path").withCause(err)
	}
	folder, err := h.worktreeFolder(req.Path)
	if err != nil {
		return relayproto.WorktreeBaseResult{}, err
	}
	// The type is asked before the content: `git show` prints a listing for a folder, which is not the content of a file.
	kind, err := runGit(r.Context(), h.limits.GitTimeout, folder, "cat-file", "-t", "HEAD:./"+req.File)
	if isMissingInHead(err) {
		return relayproto.WorktreeBaseResult{Found: false}, nil
	}
	if err != nil {
		return relayproto.WorktreeBaseResult{}, err
	}
	if kind != "blob" {
		return relayproto.WorktreeBaseResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidPath, "%s is a folder: only a file has a committed text", req.File)
	}
	shown, err := runGitRaw(r.Context(), h.limits.GitTimeout, folder, "show", "HEAD:./"+req.File)
	if err != nil {
		return relayproto.WorktreeBaseResult{}, err
	}
	if int64(len(shown)) > relayproto.MaxReadFileBytes {
		return relayproto.WorktreeBaseResult{}, newAPIError(http.StatusRequestEntityTooLarge, relayproto.CodeFileTooLarge, "the file is over %d bytes", relayproto.MaxReadFileBytes)
	}
	if !utf8.ValidString(shown) {
		return relayproto.WorktreeBaseResult{}, newAPIError(http.StatusUnprocessableEntity, relayproto.CodeNotText, "%s is not UTF-8 text", req.File)
	}
	return relayproto.WorktreeBaseResult{Found: true, Content: shown}, nil
}

// missingInHeadMessages are the two ways git says that HEAD does not hold a path: the path exists nowhere, or it exists in the
// working tree (an untracked or only staged file, the usual state of a file just created). Both mean there is no baseline.
var missingInHeadMessages = []string{"does not exist in 'HEAD'", "exists on disk, but not in 'HEAD'"}

// isMissingInHead reports whether err is git saying that HEAD does not hold the path. That is the one failure that means there
// is no baseline: every other failure of git, such as an unreadable HEAD, is an error. The node runs git with the C locale,
// so the message is the English one.
func isMissingInHead(err error) bool {
	var failure *gitFailure
	if !errors.As(err, &failure) {
		return false
	}
	for _, message := range missingInHeadMessages {
		if strings.Contains(failure.stderr, message) {
			return true
		}
	}
	return false
}

// worktreeChanges answers the changed paths of a task worktree.
func (h *GitHandler) worktreeChanges(w http.ResponseWriter, r *http.Request) {
	result, err := h.changes(r)
	h.answer(w, r, result, err)
}

// changes lists what git status reports for the worktree, with the untracked files listed one by one.
func (h *GitHandler) changes(r *http.Request) (relayproto.WorktreeChangesResult, error) {
	var req relayproto.WorktreePathRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.WorktreeChangesResult{}, err
	}
	folder, err := h.worktreeFolder(req.Path)
	if err != nil {
		return relayproto.WorktreeChangesResult{}, err
	}
	status, code, err := gitExit(r.Context(), h.limits.GitTimeout, folder, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return relayproto.WorktreeChangesResult{}, err
	}
	if code != 0 {
		return relayproto.WorktreeChangesResult{}, fmt.Errorf("git status of %s exited with %d", folder, code)
	}
	changes := parseWorktreeStatus(status)
	if len(changes) > relayproto.MaxWorktreeFiles {
		// The same cap as the file listing: a worktree over it is refused, never answered with a cut list.
		return relayproto.WorktreeChangesResult{}, newAPIError(http.StatusRequestEntityTooLarge, relayproto.CodeTooManyEntries, "the worktree has more than %d changed paths", relayproto.MaxWorktreeFiles)
	}
	return relayproto.WorktreeChangesResult{Changes: changes}, nil
}

// parseWorktreeStatus reads the NUL-separated porcelain v1 output of git status. Each entry is two status columns, a
// space and the path; a rename or copy carries its original path as the next field, which is skipped. Ignored and clean
// entries are never listed.
func parseWorktreeStatus(output string) []relayproto.WorktreeChange {
	fields := splitNUL(output)
	changes := make([]relayproto.WorktreeChange, 0, len(fields))
	for position := 0; position < len(fields); position++ {
		field := fields[position]
		if len(field) < 4 {
			continue
		}
		index, worktree := rune(field[0]), rune(field[1])
		if isRenameOrCopy(index) || isRenameOrCopy(worktree) {
			position++
		}
		kind, ok := worktreeKind(index, worktree)
		if !ok {
			continue
		}
		changes = append(changes, relayproto.WorktreeChange{
			Path:     field[3:],
			Kind:     kind,
			Staged:   index != ' ' && index != '?' && index != '!',
			Unstaged: worktree != ' ',
		})
	}
	return changes
}

// worktreeKind maps the two status columns to the wire name of a change. It reports false for ignored and clean entries.
func worktreeKind(index rune, worktree rune) (string, bool) {
	switch {
	case index == '?' && worktree == '?':
		return relayproto.ChangeUntracked, true
	case (index == '!' && worktree == '!') || (index == ' ' && worktree == ' '):
		return "", false
	case (index == 'D' && worktree == 'D') || (index == 'A' && worktree == 'A') || index == 'U' || worktree == 'U':
		return relayproto.ChangeConflicted, true
	case index == 'A':
		return relayproto.ChangeAdded, true
	case isRenameOrCopy(index) || isRenameOrCopy(worktree):
		return relayproto.ChangeRenamed, true
	case index == 'D' || worktree == 'D':
		return relayproto.ChangeDeleted, true
	default:
		return relayproto.ChangeModified, true
	}
}

// isRenameOrCopy reports whether a status column marks a rename or a copy.
func isRenameOrCopy(column rune) bool {
	return column == 'R' || column == 'C'
}

// splitNUL splits NUL-separated git output and drops the empty fields.
func splitNUL(output string) []string {
	fields := make([]string, 0)
	for _, field := range strings.Split(output, "\x00") {
		if field != "" {
			fields = append(fields, field)
		}
	}
	return fields
}

// worktreeFiles answers the files of a task worktree that git does not ignore.
func (h *GitHandler) worktreeFiles(w http.ResponseWriter, r *http.Request) {
	result, err := h.files(r)
	h.answer(w, r, result, err)
}

// files lists the tracked and the untracked files that git does not ignore. A listing over the cap is refused.
func (h *GitHandler) files(r *http.Request) (relayproto.WorktreeFilesResult, error) {
	var req relayproto.WorktreePathRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.WorktreeFilesResult{}, err
	}
	folder, err := h.worktreeFolder(req.Path)
	if err != nil {
		return relayproto.WorktreeFilesResult{}, err
	}
	listed, err := h.listFiles(r.Context(), folder)
	if err != nil {
		return relayproto.WorktreeFilesResult{}, err
	}
	return relayproto.WorktreeFilesResult{Files: listed}, nil
}

// listFiles returns the sorted files of folder that git does not ignore.
func (h *GitHandler) listFiles(ctx context.Context, folder string) ([]string, error) {
	out, code, err := gitExit(ctx, h.limits.GitTimeout, folder, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fmt.Errorf("git ls-files of %s exited with %d", folder, code)
	}
	listed := splitNUL(out)
	if len(listed) > relayproto.MaxWorktreeFiles {
		return nil, newAPIError(http.StatusRequestEntityTooLarge, relayproto.CodeTooManyEntries, "the worktree has more than %d files", relayproto.MaxWorktreeFiles)
	}
	slices.Sort(listed)
	return listed, nil
}

// worktreeSearch answers a content search of a task worktree.
func (h *GitHandler) worktreeSearch(w http.ResponseWriter, r *http.Request) {
	result, err := h.search(r)
	h.answer(w, r, result, err)
}

// search looks for the text in the files git does not ignore. Binary files and files over the search cap are skipped, the
// matches per file are capped and the total bytes read are bounded; a search that drops anything says so.
func (h *GitHandler) search(r *http.Request) (relayproto.WorktreeSearchResult, error) {
	var req relayproto.WorktreeSearchRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.WorktreeSearchResult{}, err
	}
	if req.Text == "" {
		return relayproto.WorktreeSearchResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the search text is empty")
	}
	pattern, err := searchPattern(req)
	if err != nil {
		return relayproto.WorktreeSearchResult{}, newAPIError(http.StatusBadRequest, relayproto.CodeInvalidRequest, "the search is not valid").withCause(err)
	}
	folder, err := h.worktreeFolder(req.Path)
	if err != nil {
		return relayproto.WorktreeSearchResult{}, err
	}
	listed, err := h.listFiles(r.Context(), folder)
	if err != nil {
		return relayproto.WorktreeSearchResult{}, err
	}
	result := relayproto.WorktreeSearchResult{Files: []relayproto.SearchFile{}}
	var scanned int64
	for _, rel := range listed {
		if len(result.Files) == relayproto.MaxSearchFiles || scanned >= relayproto.MaxSearchTotalBytes {
			result.Truncated = true
			break
		}
		if err := r.Context().Err(); err != nil {
			return relayproto.WorktreeSearchResult{}, fmt.Errorf("search cancelled: %w", err)
		}
		file, read, ok := scanWorktreeFile(folder, rel, pattern)
		scanned += read
		if ok {
			result.Files = append(result.Files, file)
		}
	}
	return result, nil
}

// searchPattern compiles the search the way the local search does: RE2, literal unless Regex, whole words and case
// folding as asked.
func searchPattern(req relayproto.WorktreeSearchRequest) (*regexp.Regexp, error) {
	expr := req.Text
	if !req.Regex {
		expr = regexp.QuoteMeta(expr)
	}
	if req.WholeWord {
		expr = `\b(?:` + expr + `)\b`
	}
	if !req.CaseSensitive {
		expr = "(?i)" + expr
	}
	compiled, err := regexp.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf("compile the search pattern: %w", err)
	}
	return compiled, nil
}

// scanWorktreeFile searches one listed file. It returns the file when it has hits, and the bytes it read. A symlink, a
// file over the search cap and a binary file are skipped without reading their content, and so is a file whose folder
// leaves the worktree through a link.
func scanWorktreeFile(folder string, rel string, pattern *regexp.Regexp) (relayproto.SearchFile, int64, bool) {
	target, confined := confinedPath(folder, rel)
	if !confined {
		return relayproto.SearchFile{}, 0, false
	}
	info, err := os.Lstat(target)
	if err != nil || !info.Mode().IsRegular() || info.Size() > relayproto.MaxSearchFileBytes {
		return relayproto.SearchFile{}, 0, false
	}
	content, err := os.ReadFile(target)
	if err != nil {
		return relayproto.SearchFile{}, 0, false
	}
	sniff := content[:min(len(content), binarySniffBytes)]
	if bytes.IndexByte(sniff, 0) >= 0 {
		return relayproto.SearchFile{}, int64(len(content)), false
	}
	file := relayproto.SearchFile{Path: rel, Matches: []relayproto.SearchMatch{}}
	for number, line := range strings.Split(string(content), "\n") {
		for _, span := range pattern.FindAllStringIndex(line, -1) {
			file.Total++
			if len(file.Matches) < relayproto.MaxSearchMatchesPerFile {
				file.Matches = append(file.Matches, relayproto.SearchMatch{
					Line:    number + 1,
					Col:     utf8.RuneCountInString(line[:span[0]]) + 1,
					Len:     utf8.RuneCountInString(line[span[0]:span[1]]),
					Snippet: snippetOf(line),
				})
			}
		}
	}
	return file, int64(len(content)), file.Total > 0
}

// confinedPath returns the path of rel under folder with the folder of the file resolved after symlinks. Lstat checks only the
// last element of a path, so a folder replaced by a link out of the worktree would otherwise be followed: the resolved
// folder must still lie inside the worktree. ok is false when it does not, or when it cannot be resolved.
func confinedPath(folder string, rel string) (string, bool) {
	target := filepath.Join(folder, filepath.FromSlash(rel))
	parent, err := filepath.EvalSymlinks(filepath.Dir(target))
	if err != nil || !within(folder, parent) {
		return "", false
	}
	return filepath.Join(parent, filepath.Base(target)), true
}

// snippetOf returns line without its terminator, cut at a rune boundary below the snippet cap.
func snippetOf(line string) string {
	line = strings.TrimRight(line, "\r")
	if len(line) <= relayproto.MaxSearchSnippetBytes {
		return line
	}
	cut := relayproto.MaxSearchSnippetBytes
	for cut > 0 && !utf8.RuneStart(line[cut]) {
		cut--
	}
	return line[:cut]
}

// worktreeImage answers one image of a task worktree, or only checks it.
func (h *GitHandler) worktreeImage(w http.ResponseWriter, r *http.Request) {
	result, err := h.image(r)
	h.answer(w, r, result, err)
}

// image returns the bytes of one image file, or nothing for a check. The check still refuses a file over the cap.
func (h *GitHandler) image(r *http.Request) (relayproto.WorktreeImageResult, error) {
	var req relayproto.WorktreeImageRequest
	if err := decodeRequest(r, &req); err != nil {
		return relayproto.WorktreeImageResult{}, err
	}
	target, info, err := h.worktreeFile(req.Path, req.File)
	if err != nil {
		return relayproto.WorktreeImageResult{}, err
	}
	if info.Size() > relayproto.MaxReadImageBytes {
		return relayproto.WorktreeImageResult{}, newAPIError(http.StatusRequestEntityTooLarge, relayproto.CodeFileTooLarge, "the image is over %d bytes", relayproto.MaxReadImageBytes)
	}
	if req.CheckOnly {
		return relayproto.WorktreeImageResult{}, nil
	}
	content, err := readCapped(target, relayproto.MaxReadImageBytes)
	if err != nil {
		return relayproto.WorktreeImageResult{}, err
	}
	return relayproto.WorktreeImageResult{Content: content}, nil
}
