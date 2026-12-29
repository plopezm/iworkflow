package sidechannel

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	toml "github.com/pelletier/go-toml/v2"
)

const (
	// codexConfigFile is the config file of the codex home.
	codexConfigFile = "config.toml"
	// codexBeginMarker and codexEndMarker delimit the block iworkflow owns in config.toml. Only the hook groups between them
	// are ever replaced or removed; any other line between them is kept, since codex may write its own there.
	codexBeginMarker = "# >>> iworkflow codex status hooks >>>"
	codexEndMarker   = "# <<< iworkflow codex status hooks <<<"
	codexHomeMode    = 0o700
	codexFileMode    = 0o600
)

// codexHookEvents are the codex events the block hooks, by their names in config.toml. Codex reports them as
// userPromptSubmit, stop, permissionRequest and postToolUse; the names are the table keys of the config.
var codexHookEvents = []string{"UserPromptSubmit", "Stop", "PermissionRequest", "PostToolUse"}

// codexBlockNotes are the comment lines that open the block. They are the block's own text: a rewrite drops them and writes
// them again.
var codexBlockNotes = []string{
	"# Added by iworkflow: codex reports the task status (running, settled, needs attention) through these hooks.\n",
	"# Codex runs them only after you approve them in its own hook review. Delete this block to turn them off.\n",
	"# iworkflow rewrites its own hook groups between the markers; any other line between them is kept.\n",
}

// codexConfigMu serialises the writers of config.toml in this process.
var codexConfigMu sync.Mutex

var (
	// ErrCodexConfigConflict means a write would leave the user's config invalid or change a value that is not an iworkflow hook
	// group. Nothing is written.
	ErrCodexConfigConflict = errors.New("the codex config defines the hooks in a form iworkflow cannot add to")
	// ErrCodexConfigInvalid means the existing config does not parse as TOML. Nothing is written.
	ErrCodexConfigInvalid = errors.New("the codex config does not parse")
	// ErrCodexBlockBroken means the block iworkflow owns is only half there (one marker). Nothing is written.
	ErrCodexBlockBroken = errors.New("the iworkflow block of the codex config is broken")
)

// CodexHookEvents returns the codex events the block hooks, in their order.
func CodexHookEvents() []string {
	return slices.Clone(codexHookEvents)
}

// CodexHome returns the codex home of the environment: CODEX_HOME when it is set, else the .codex folder of the user.
func CodexHome(getenv func(string) string) string {
	if home := getenv("CODEX_HOME"); home != "" {
		return home
	}
	return filepath.Join(getenv("HOME"), ".codex")
}

// InstallCodexHooks makes the block of config.toml under home hook the codex events to exe. The block goes at the end of the
// file, after the user's settings and hooks, so the position of the user's own hooks is not changed. A block that is already
// there keeps the lines codex wrote between its markers. It reports whether the file changed: a block that is already the one
// it would write is left alone, which keeps the approval codex gave to it. A config that does not parse, or a write that would
// change anything but the hook groups, is refused. The write is atomic: a temporary file is renamed over config.toml.
func InstallCodexHooks(home string, exe string) (bool, error) {
	codexConfigMu.Lock()
	defer codexConfigMu.Unlock()
	path := configPath(home)
	current, mode, exists, err := readCodexConfig(path)
	if err != nil {
		return false, err
	}
	begin, end, found, err := locateBlock(current)
	if err != nil {
		return false, err
	}
	// Hook groups iworkflow wrote whose markers were lost are removed wherever they are: the block is written once, not beside them.
	var next string
	if found {
		next = dropStrayGroups(current[:begin]) + codexBlock(exe, blockExtra(current[begin:end])) + dropStrayGroups(current[end:])
	} else {
		next = dropStrayGroups(current)
		if next != "" {
			next += "\n"
		}
		next += codexBlock(exe, "")
	}
	if err := checkCodexWrite(current, next, len(codexHookEvents)); err != nil {
		return false, err
	}
	if next == current {
		return false, nil
	}
	if err := writeCodexConfig(path, next, mode, exists); err != nil {
		return false, err
	}
	return true, nil
}

// RemoveCodexHooks removes the hook groups of the block from config.toml under home and reports whether it changed. The newline
// that InstallCodexHooks put before the block goes too, so an install followed by a remove restores the file byte for byte.
// Lines codex wrote between the markers are kept where the block was. A file that is empty after the removal is deleted.
func RemoveCodexHooks(home string) (bool, error) {
	codexConfigMu.Lock()
	defer codexConfigMu.Unlock()
	path := configPath(home)
	current, mode, exists, err := readCodexConfig(path)
	if err != nil || !exists {
		return false, err
	}
	begin, end, found, err := locateBlock(current)
	if err != nil {
		return false, err
	}
	var next string
	if found {
		extra := blockExtra(current[begin:end])
		start := begin
		if extra == "" && begin > 0 && current[begin-1] == '\n' {
			start = begin - 1
		}
		next = dropStrayGroups(current[:start]) + extra + dropStrayGroups(current[end:])
	} else {
		// A block whose markers were lost leaves its hook groups behind: those go too, so codex runs no hook of iworkflow.
		next = dropStrayGroups(current)
		if next == current {
			return false, nil
		}
	}
	if err := checkCodexWrite(current, next, 0); err != nil {
		return false, err
	}
	if strings.TrimSpace(next) == "" && !linked(filepath.Join(home, codexConfigFile)) {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("remove the codex config: %w", err)
		}
		return true, nil
	}
	if err := writeCodexConfig(path, next, mode, exists); err != nil {
		return false, err
	}
	return true, nil
}

// codexBlock is the text of the block that hooks the codex events to exe. The command is the same for every task: it names
// the binary, the target and the event. The events file of a task travels in the environment. extra is the lines codex wrote
// between the markers; they follow the hook groups.
func codexBlock(exe string, extra string) string {
	var b strings.Builder
	b.WriteString(codexBeginMarker + "\n")
	for _, note := range codexBlockNotes {
		b.WriteString(note)
	}
	for _, event := range codexHookEvents {
		command := shellQuote(exe) + " " + Command + " " + CodexTarget + " " + CodexEventFlag + " " + event
		fmt.Fprintf(&b, "[[hooks.%s]]\n[[hooks.%s.hooks]]\ntype = \"command\"\ncommand = \"%s\"\n", event, event, tomlEscape(command))
	}
	b.WriteString(extra)
	b.WriteString(codexEndMarker + "\n")
	return b.String()
}

// shellQuote quotes s as one shell word: codex runs the command through a shell, so a space or a quote in the path of the
// binary must not split it.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// tomlEscape escapes s for a basic string of TOML.
func tomlEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// locateBlock returns the byte range of the block in content: from the start of its begin line to the end of its end line.
// found is false when content has no block. A block with one marker, or two blocks, is broken and not touched.
func locateBlock(content string) (begin int, end int, found bool, err error) {
	begin, end = -1, -1
	offset := 0
	for offset < len(content) {
		lineEnd := len(content)
		if next := strings.IndexByte(content[offset:], '\n'); next >= 0 {
			lineEnd = offset + next + 1
		}
		switch strings.TrimSpace(content[offset:lineEnd]) {
		case codexBeginMarker:
			if begin >= 0 {
				return 0, 0, false, ErrCodexBlockBroken
			}
			begin = offset
		case codexEndMarker:
			if begin < 0 || end >= 0 {
				return 0, 0, false, ErrCodexBlockBroken
			}
			end = lineEnd
		}
		offset = lineEnd
	}
	switch {
	case begin < 0 && end < 0:
		return 0, 0, false, nil
	case begin < 0 || end < 0:
		return 0, 0, false, ErrCodexBlockBroken
	default:
		return begin, end, true, nil
	}
}

// blockExtra returns the lines between the markers of a block (region, from its begin line to its end line) that are not the
// block's own: its notes and its hook groups. What codex wrote there is returned as it is, for it is kept.
func blockExtra(region string) string {
	lines := strings.SplitAfter(region, "\n")
	if last := len(lines) - 1; lines[last] == "" {
		lines = lines[:last]
	}
	inner := lines[1 : len(lines)-1]
	var extra strings.Builder
	for i := 0; i < len(inner); i++ {
		switch {
		case slices.Contains(codexBlockNotes, inner[i]):
		case i+4 <= len(inner) && isOwnGroupLines(inner[i:i+4]):
			i += 3
		default:
			extra.WriteString(inner[i])
		}
	}
	return extra.String()
}

// isOwnGroupLines reports whether four lines are one hook group the block writes: its event header, its command header, the
// command type and the command.
func isOwnGroupLines(lines []string) bool {
	for _, event := range codexHookEvents {
		if lines[0] == "[[hooks."+event+"]]\n" && lines[1] == "[[hooks."+event+".hooks]]\n" && lines[2] == "type = \"command\"\n" &&
			strings.HasPrefix(lines[3], "command = \"'") && strings.HasSuffix(lines[3], tomlEscape(" "+Command+" "+CodexTarget+" "+CodexEventFlag+" "+event)+"\"\n") {
			return true
		}
	}
	return false
}

// checkCodexWrite refuses a write the codex config cannot take: a before that does not parse, an after that does not parse,
// an after that changes any value other than the iworkflow hook groups, or one that does not hold exactly groups of them.
func checkCodexWrite(before string, after string, groups int) error {
	was, err := parseCodexConfig(before)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCodexConfigInvalid, err)
	}
	now, err := parseCodexConfig(after)
	if err != nil {
		return fmt.Errorf("%w: the write would make it invalid: %w", ErrCodexConfigConflict, err)
	}
	if !reflect.DeepEqual(withoutOwnGroups(was), withoutOwnGroups(now)) {
		return fmt.Errorf("%w: the write would change a value outside the iworkflow hook groups", ErrCodexConfigConflict)
	}
	if n := countOwnGroups(now); n != groups {
		return fmt.Errorf("%w: the write would leave %d iworkflow hook groups, want %d", ErrCodexConfigConflict, n, groups)
	}
	return nil
}

// parseCodexConfig parses content as TOML into plain values: tables are map[string]any and arrays are []any.
func parseCodexConfig(content string) (map[string]any, error) {
	doc := map[string]any{}
	if err := toml.Unmarshal([]byte(content), &doc); err != nil {
		return nil, fmt.Errorf("parse the codex config: %w", err)
	}
	return plainTOML(doc).(map[string]any), nil
}

// plainTOML converts the array-of-tables values of the parser to []any, so that every array has one type.
func plainTOML(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			out[key] = plainTOML(item)
		}
		return out
	case []map[string]any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = plainTOML(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = plainTOML(item)
		}
		return out
	default:
		return value
	}
}

// withoutOwnGroups returns doc without the hook groups iworkflow writes. Every other value is kept, so two documents are equal
// here when they differ only by those groups.
func withoutOwnGroups(doc map[string]any) map[string]any {
	out := make(map[string]any, len(doc))
	for key, value := range doc {
		out[key] = value
	}
	hooks, ok := doc["hooks"].(map[string]any)
	if !ok {
		return out
	}
	kept := make(map[string]any, len(hooks))
	for key, value := range hooks {
		kept[key] = value
	}
	for _, event := range codexHookEvents {
		groups, ok := hooks[event].([]any)
		if !ok {
			continue
		}
		var rest []any
		for _, group := range groups {
			if !isOwnGroup(group, event) {
				rest = append(rest, group)
			}
		}
		switch {
		case len(rest) == len(groups):
		case len(rest) == 0:
			delete(kept, event)
		default:
			kept[event] = rest
		}
	}
	if len(kept) == 0 {
		delete(out, "hooks")
	} else {
		out["hooks"] = kept
	}
	return out
}

// dropStrayGroups removes the hook groups iworkflow writes from content, outside any block: a block whose markers were lost
// leaves them behind. Only the exact lines of a group go; every other line is kept.
func dropStrayGroups(content string) string {
	lines := strings.SplitAfter(content, "\n")
	var kept strings.Builder
	for i := 0; i < len(lines); i++ {
		if i+4 <= len(lines) && isOwnGroupLines(lines[i:i+4]) {
			i += 3
			continue
		}
		kept.WriteString(lines[i])
	}
	return kept.String()
}

// countOwnGroups counts the hook groups iworkflow writes in doc.
func countOwnGroups(doc map[string]any) int {
	hooks, ok := doc["hooks"].(map[string]any)
	if !ok {
		return 0
	}
	count := 0
	for _, event := range codexHookEvents {
		groups, _ := hooks[event].([]any)
		for _, group := range groups {
			if isOwnGroup(group, event) {
				count++
			}
		}
	}
	return count
}

// isOwnGroup reports whether group, a hook group of event, is one the block writes: one command hook that runs the binary with
// this event. The binary path may differ from the one of the current install.
func isOwnGroup(group any, event string) bool {
	table, ok := group.(map[string]any)
	if !ok || len(table) != 1 {
		return false
	}
	hooks, ok := table["hooks"].([]any)
	if !ok || len(hooks) != 1 {
		return false
	}
	hook, ok := hooks[0].(map[string]any)
	if !ok || len(hook) != 2 || hook["type"] != "command" {
		return false
	}
	command, ok := hook["command"].(string)
	return ok && strings.HasPrefix(command, "'") && strings.HasSuffix(command, " "+Command+" "+CodexTarget+" "+CodexEventFlag+" "+event)
}

// configPath is the file config.toml of home, or the target of a symbolic link at it (also when the target does not exist yet).
func configPath(home string) string {
	path := filepath.Join(home, codexConfigFile)
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}
	if target, err := os.Readlink(path); err == nil {
		if !filepath.IsAbs(target) {
			target = filepath.Join(home, target)
		}
		return target
	}
	return path
}

// linked reports whether path is a symbolic link.
func linked(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&fs.ModeSymlink != 0
}

// readCodexConfig returns the config file of home, its mode, and whether it exists. A missing file is empty.
func readCodexConfig(path string) (content string, mode os.FileMode, exists bool, err error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", codexFileMode, false, nil
	}
	if err != nil {
		return "", 0, false, fmt.Errorf("read the codex config: %w", err)
	}
	raw, err := os.ReadFile(path) //nolint:gosec // the path is the config of the codex home the user runs
	if err != nil {
		return "", 0, false, fmt.Errorf("read the codex config: %w", err)
	}
	return string(raw), info.Mode().Perm(), true, nil
}

// writeCodexConfig writes content as the config of home through a temporary file in the same folder, renamed over the
// config, so a reader sees the old file or the new one, never a part. The mode of an existing file is kept.
func writeCodexConfig(path string, content string, mode os.FileMode, exists bool) error {
	dir := filepath.Dir(path)
	if !exists {
		if err := os.MkdirAll(dir, codexHomeMode); err != nil {
			return fmt.Errorf("create the codex home: %w", err)
		}
	}
	tmp, err := os.CreateTemp(dir, ".config.toml.iwf-*")
	if err != nil {
		return fmt.Errorf("write the codex config: %w", err)
	}
	tmpPath := tmp.Name()
	_, writeErr := tmp.WriteString(content)
	syncErr := tmp.Sync()
	closeErr := tmp.Close()
	if err := errors.Join(writeErr, syncErr, closeErr, os.Chmod(tmpPath, mode)); err != nil {
		_ = os.Remove(tmpPath) // best effort: the temporary file is ours and holds nothing the user needs
		return fmt.Errorf("write the codex config: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath) // best effort: as above
		return fmt.Errorf("replace the codex config: %w", err)
	}
	return nil
}
