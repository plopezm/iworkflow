package application

import (
	"context"
	"fmt"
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

// patchLinePrefixes start the lines git writes inside one file of a plain unified diff. Any other line is not attributable to a file.
var patchLinePrefixes = []string{
	"index ", "--- ", "+++ ", "@@", "+", "-", " ", "\\", "new file mode ", "deleted file mode ", "old mode ", "new mode ",
	"similarity index ", "dissimilarity index ", "rename from ", "rename to ", "copy from ", "copy to ", "Binary files ",
}

// diffFile is one file of a unified diff. Name is its new path (raw, not escaped); Protected says its contents are left out;
// Body is its text, header included. Text that no readable header names has an empty Name and is Protected, so nothing unreadable
// is shown.
type diffFile struct {
	Name      string
	Protected bool
	Body      string
}

// splitDiff splits a unified diff into its files, in order. Text that no readable header names is a file with an empty Name and is
// Protected: the text before the first header, and every line git would not write inside a file (a colour code, say), up to the
// next header. So an unattributable line never joins the file before it.
func splitDiff(patch string, protected func(string) bool) []diffFile {
	var files []diffFile
	var body strings.Builder
	current := diffFile{Protected: true}
	flush := func() {
		current.Body = body.String()
		body.Reset()
		if current.Body != "" {
			files = append(files, current)
		}
	}
	for _, line := range strings.SplitAfter(patch, "\n") {
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, diffHeaderPrefix):
			flush()
			name, isProtected := readDiffHeader(strings.TrimRight(line, "\r\n"), protected)
			current = diffFile{Name: name, Protected: isProtected}
		case !attributable(line) && (current.Name != "" || !current.Protected):
			flush()
			current = diffFile{Protected: true}
		}
		body.WriteString(line)
	}
	flush()
	return files
}

// attributable reports whether git writes the line inside a file of a plain unified diff.
func attributable(line string) bool {
	for _, prefix := range patchLinePrefixes {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

// readDiffHeader returns the new path of the file a "diff --git" header names, and whether its contents are protected. A header
// that names no path is unreadable: it names no file and is protected. A path that git quotes is unquoted first. An unquoted path
// may contain " b/", so the header has several readings, and the file is protected when any reading is.
func readDiffHeader(header string, protected func(string) bool) (string, bool) {
	readings := headerPaths(strings.TrimPrefix(header, diffHeaderPrefix))
	if len(readings) == 0 {
		return "", true
	}
	name := ""
	isProtected := false
	for _, reading := range readings {
		name = reading[1]
		isProtected = isProtected || protected(reading[0]) || protected(reading[1])
	}
	return name, isProtected
}

// headerPaths returns each reading of the two paths of a header, without their a/ and b/ prefixes. Every space is a possible split.
func headerPaths(rest string) [][2]string {
	var readings [][2]string
	for i := 0; i < len(rest); i++ {
		if rest[i] != ' ' {
			continue
		}
		oldPath, okOld := sidePath(rest[:i], "a/")
		newPath, okNew := sidePath(rest[i+1:], "b/")
		if okOld && okNew {
			readings = append(readings, [2]string{oldPath, newPath})
		}
	}
	return readings
}

// sidePath returns the path of one side of a header, without its prefix. A side is a plain path, or a quoted one that takes the
// whole side.
func sidePath(side string, prefix string) (string, bool) {
	path := side
	if strings.HasPrefix(side, `"`) {
		unquoted, end, ok := unquoteC(side)
		if !ok || end != len(side) {
			return "", false
		}
		path = unquoted
	}
	if !strings.HasPrefix(path, prefix) {
		return "", false
	}
	return path[len(prefix):], true
}

// unquoteC reads the C-style quoted string at the start of s, as git writes a path. It returns the text, the index just past the
// closing quote, and whether the quoting is valid.
func unquoteC(s string) (string, int, bool) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			return b.String(), i + 1, true
		}
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(s) {
			return "", 0, false
		}
		switch e := s[i]; e {
		case 'a':
			b.WriteByte('\a')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'v':
			b.WriteByte('\v')
		case '"', '\\':
			b.WriteByte(e)
		default:
			// An octal escape is three digits, the first at most 3: one byte.
			if i+2 >= len(s) || s[i] < '0' || s[i] > '3' || !isOctal(s[i+1]) || !isOctal(s[i+2]) {
				return "", 0, false
			}
			b.WriteByte((s[i]-'0')*64 + (s[i+1]-'0')*8 + (s[i+2] - '0'))
			i += 2
		}
	}
	return "", 0, false
}

// isOctal reports whether c is an octal digit.
func isOctal(c byte) bool {
	return c >= '0' && c <= '7'
}

// renderDiffFile returns the text a diff shows for one file: its body, or a note when its contents are protected or no header
// names them.
func renderDiffFile(file diffFile) string {
	if !file.Protected {
		return file.Body
	}
	if file.Name == "" {
		return "[text that no file header names omitted]\n"
	}
	return "[contents of " + ReadableText(file.Name) + " omitted: protected file]\n"
}

// readableDiffText makes diff text safe for the model: credentials are scrubbed, and each character a reader cannot see is shown as
// an escape. Line breaks and tabs stay, so tab-indented code reads as it is.
func readableDiffText(text string) string {
	return showHiddenKeeping(ScrubResult(nil, text), true, true)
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
// the whole diff; with file it is that file only, and a file the task does not change is an error, unless the app cut the diff. The contents of a protected file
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
			if diff.Truncated {
				return cutNote + cutFileNote(diff.Stat, file), nil
			}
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

// cutFileNote says what the diffstat shows of a file that a cut diff does not reach. A file the stat lists is changed; the cut is why
// its contents are not shown, so it is never reported as unchanged.
func cutFileNote(stat string, file string) string {
	for _, line := range strings.Split(stat, "\n") {
		name, _, found := strings.Cut(line, "|")
		if !found || statDestination(strings.TrimSpace(name)) != file {
			continue
		}
		return "file " + ReadableText(file) + " is changed, but the part of the diff that shows it is past the cut\n"
	}
	return "file " + ReadableText(file) + " is not in the part of the diff shown, and the diffstat does not list it; the diff was cut, so the task may still change it\n"
}

// statDestination returns the new path of a --stat name. git writes a rename as "old => new" or "dir/{old => new}/file".
func statDestination(name string) string {
	before, after, renamed := strings.Cut(name, " => ")
	if !renamed {
		return name
	}
	prefix, _, braced := strings.Cut(before, "{")
	if !braced {
		return after
	}
	middle, suffix, _ := strings.Cut(after, "}")
	return strings.ReplaceAll(prefix+middle+suffix, "//", "/")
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
