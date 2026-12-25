package application

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	berrors "iworkflow/internal/modules/bots/domain/errors"
)

const (
	// maxCorrectionRunes is the longest correction a bot may send. A longer one is refused, not cut, so the approval shows it whole.
	maxCorrectionRunes int = 4000
	// resultMessages is how many of the last messages of the agent a result shows.
	resultMessages int = 3
	// reviewPageBytes bounds one page of a result or a diff, so the page with its header stays inside the result bound.
	reviewPageBytes int = 8 << 10
	// pageNoteReserve is the room kept at the end of a page for the note that says which page it is.
	pageNoteReserve int = 160
	// fileListBytes bounds the list of changed files that a whole diff starts with.
	fileListBytes int = 2 << 10
	// diffHeaderPrefix starts the header line of each file of a unified diff.
	diffHeaderPrefix string = "diff --git "
)

// diffHeader reads "diff --git a/<old> b/<new>". A path that git quotes does not match, and its file is then left out.
var diffHeader = regexp.MustCompile(`^diff --git a/(.+) b/(.+)$`)

// diffFile is one file of a unified diff. Name is its new path (raw, not escaped); Protected says its contents are left out;
// Body is its text, header included. A file whose header cannot be read is Protected, so nothing unreadable is shown.
type diffFile struct {
	Name      string
	Protected bool
	Body      string
}

// splitDiff splits a unified diff into its files, in order. Text before the first header is kept as a file without a name.
func splitDiff(patch string, protected func(string) bool) []diffFile {
	type chunk struct {
		header string
		body   strings.Builder
	}
	var chunks []*chunk
	for _, line := range strings.SplitAfter(patch, "\n") {
		if strings.HasPrefix(line, diffHeaderPrefix) {
			chunks = append(chunks, &chunk{header: strings.TrimRight(line, "\r\n")})
		} else if len(chunks) == 0 {
			if line == "" {
				continue
			}
			chunks = append(chunks, &chunk{})
		}
		chunks[len(chunks)-1].body.WriteString(line)
	}
	files := make([]diffFile, 0, len(chunks))
	for _, c := range chunks {
		file := diffFile{Body: c.body.String()}
		if c.header != "" {
			file.Name, file.Protected = readDiffHeader(c.header, protected)
		}
		files = append(files, file)
	}
	return files
}

// readDiffHeader returns the new path of a file and whether its contents are protected. A header that cannot be read names the
// whole line and is protected.
func readDiffHeader(header string, protected func(string) bool) (string, bool) {
	match := diffHeader.FindStringSubmatch(header)
	if match == nil {
		return header, true
	}
	return match[2], protected(match[1]) || protected(match[2])
}

// renderDiffFile returns the text a diff shows for one file: its body, or a note when its contents are protected.
func renderDiffFile(file diffFile) string {
	if file.Protected {
		return "[contents of " + ReadableText(file.Name) + " omitted: protected file]\n"
	}
	return file.Body
}

// readableDiffText makes diff text safe for the model: credentials are scrubbed, and each character a reader cannot see is shown as
// an escape. Line breaks stay.
func readableDiffText(text string) string {
	return showHidden(ScrubResult(nil, text), true)
}

// fileList names the changed files, one per line, with a note on the protected ones, bounded.
func fileList(files []diffFile) string {
	var b strings.Builder
	count := 0
	for _, file := range files {
		if file.Name == "" {
			continue
		}
		count++
		b.WriteString("- " + ReadableText(file.Name))
		if file.Protected {
			b.WriteString(" (contents omitted: protected file)")
		}
		b.WriteString("\n")
	}
	if count == 0 {
		return "no file changed"
	}
	return boundList(strings.TrimRight(b.String(), "\n"), fileListBytes)
}

// boundList cuts a list to limit bytes and says how much was left out.
func boundList(text string, limit int) string {
	return cutBytes(text, limit, func(removed int) string {
		return fmt.Sprintf("\n[list truncated: %d bytes left out]", removed)
	})
}

// pageOf returns one page of text and the number of pages. A text that is longer than a page is cut at a line break when one is
// near, never inside a character. Asking for a page past the last is an error.
func pageOf(text string, page int) (string, int, error) {
	size := reviewPageBytes - pageNoteReserve
	var pages []string
	rest := text
	for len(rest) > size {
		cut := pageCut(rest, size)
		pages = append(pages, rest[:cut])
		rest = rest[cut:]
	}
	pages = append(pages, rest)
	if page > len(pages) {
		return "", len(pages), fmt.Errorf("%w: page %d is past the last page, %d", berrors.ErrInvalidToolCall, page, len(pages))
	}
	if len(pages) == 1 {
		return pages[0], 1, nil
	}
	note := fmt.Sprintf("\n[page %d of %d]", page, len(pages))
	if page < len(pages) {
		note = fmt.Sprintf("\n[page %d of %d: ask for page %d to read on]", page, len(pages), page+1)
	}
	return pages[page-1] + note, len(pages), nil
}

// pageCut returns where the first page of s ends: at the last line break within the size, or at the size, never inside a character.
func pageCut(s string, size int) int {
	cut := size
	if line := strings.LastIndexByte(s[:cut], '\n'); line > cut-1024 && line > 0 {
		cut = line + 1
	}
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return cut
}

// Messages returns one page of the last messages the agent wrote to a task. A task whose agent wrote none says so.
func (u *TaskControl) Messages(ctx context.Context, id string, page int) (string, error) {
	if !validControlID(id) {
		return "", fmt.Errorf("%w: the task id must be a UUID", berrors.ErrInvalidToolCall)
	}
	if page < 1 {
		return "", fmt.Errorf("%w: pages start at 1", berrors.ErrInvalidToolCall)
	}
	messages, err := u.deps.Tasks.TaskMessages(ctx, id, resultMessages)
	if err != nil {
		return "", fmt.Errorf("read messages: %w", err)
	}
	body := "the agent wrote no message yet"
	if len(messages) > 0 {
		shown := make([]string, 0, len(messages))
		for _, message := range messages {
			shown = append(shown, readableDiffText(message))
		}
		body = strings.Join(shown, "\n\n---\n\n")
	}
	chunk, _, err := pageOf(body, page)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("last messages of the agent (up to %d):\n%s", resultMessages, chunk), nil
}

// Diff returns one page of the diff of a task against its base. With file empty it starts with the list of the changed files, then
// the whole diff; with file it is that file only, and a file the task does not change is an error. The contents of a protected file
// are never in it.
func (u *TaskControl) Diff(ctx context.Context, id string, file string, page int) (string, error) {
	if !validControlID(id) {
		return "", fmt.Errorf("%w: the task id must be a UUID", berrors.ErrInvalidToolCall)
	}
	if page < 1 {
		return "", fmt.Errorf("%w: pages start at 1", berrors.ErrInvalidToolCall)
	}
	diff, err := u.deps.Tasks.TaskDiff(ctx, id)
	if err != nil {
		return "", fmt.Errorf("read diff: %w", err)
	}
	files := splitDiff(diff.Patch, u.deps.Protected)
	cutNote := ""
	if diff.Truncated {
		cutNote = "the app cut this diff: the rest of the changes are not shown\n"
	}
	if file != "" {
		chosen, ok := findDiffFile(files, file)
		if !ok {
			return "", fmt.Errorf("%w: the task changes no file named %s", berrors.ErrInvalidToolCall, ReadableText(file))
		}
		chunk, _, err := pageOf(readableDiffText(renderDiffFile(chosen)), page)
		if err != nil {
			return "", err
		}
		return cutNote + "file " + ReadableText(chosen.Name) + ":\n" + chunk, nil
	}
	var whole strings.Builder
	for _, changed := range files {
		whole.WriteString(renderDiffFile(changed))
	}
	chunk, _, err := pageOf(readableDiffText(whole.String()), page)
	if err != nil {
		return "", err
	}
	return cutNote + "files changed:\n" + fileList(files) + "\n\ndiff:\n" + chunk, nil
}

// findDiffFile returns the file of the diff with the path name.
func findDiffFile(files []diffFile, name string) (diffFile, bool) {
	for _, file := range files {
		if file.Name == name {
			return file, true
		}
	}
	return diffFile{}, false
}
