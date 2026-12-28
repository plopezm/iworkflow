package sidechannel

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const (
	// codexConfigFile is the config file of the codex home.
	codexConfigFile = "config.toml"
	// codexBeginMarker and codexEndMarker delimit the block iworkflow owns in config.toml. Only the lines between them are
	// ever replaced or removed; everything else in the file is the user's.
	codexBeginMarker = "# >>> iworkflow codex status hooks >>>"
	codexEndMarker   = "# <<< iworkflow codex status hooks <<<"
	codexHomeMode    = 0o700
	codexFileMode    = 0o600
)

// codexHookEvents are the codex events the block hooks, by their names in config.toml. Codex reports them as
// userPromptSubmit, stop, permissionRequest and postToolUse; the names are the table keys of the config.
var codexHookEvents = []string{"UserPromptSubmit", "Stop", "PermissionRequest", "PostToolUse"}

// codexConfigMu serialises the writers of config.toml in this process.
var codexConfigMu sync.Mutex

var (
	// ErrCodexConfigConflict means the user's config defines a hooks table in a form the block cannot join. Nothing is written.
	ErrCodexConfigConflict = errors.New("the codex config defines the hooks in a form iworkflow cannot add to")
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
// file, after the user's settings and hooks, so the position of the user's own hooks is not changed. It reports whether the
// file changed: a block that is already the one it would write is left alone, which keeps the approval codex gave to it.
// The write is atomic: a temporary file is renamed over config.toml.
func InstallCodexHooks(home string, exe string) (bool, error) {
	codexConfigMu.Lock()
	defer codexConfigMu.Unlock()
	path := configPath(home)
	current, mode, exists, err := readCodexConfig(path)
	if err != nil {
		return false, err
	}
	block := codexBlock(exe)
	begin, end, found, err := locateBlock(current)
	if err != nil {
		return false, err
	}
	var next string
	if found {
		if current[begin:end] == block {
			return false, nil
		}
		next = current[:begin] + block + current[end:]
	} else {
		if err := checkNoConflict(current); err != nil {
			return false, err
		}
		next = current
		if next != "" {
			next += "\n"
		}
		next += block
	}
	if err := writeCodexConfig(path, next, mode, exists); err != nil {
		return false, err
	}
	return true, nil
}

// RemoveCodexHooks removes the block from config.toml under home and reports whether it changed. The newline that
// InstallCodexHooks put before the block goes too, so an install followed by a remove restores the file byte for byte. A
// file that is empty after the removal is deleted.
func RemoveCodexHooks(home string) (bool, error) {
	codexConfigMu.Lock()
	defer codexConfigMu.Unlock()
	path := configPath(home)
	current, mode, exists, err := readCodexConfig(path)
	if err != nil || !exists {
		return false, err
	}
	begin, end, found, err := locateBlock(current)
	if err != nil || !found {
		return false, err
	}
	start := begin
	if begin > 0 && current[begin-1] == '\n' {
		start = begin - 1
	}
	next := current[:start] + current[end:]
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
// the binary, the target and the event. The events file of a task travels in the environment.
func codexBlock(exe string) string {
	var b strings.Builder
	b.WriteString(codexBeginMarker + "\n")
	b.WriteString("# Added by iworkflow: codex reports the task status (running, settled, needs attention) through these hooks.\n")
	b.WriteString("# Codex runs them only after you approve them in its own hook review. Delete this block to turn them off.\n")
	b.WriteString("# iworkflow replaces what is between the markers; keep your own settings outside them.\n")
	for _, event := range codexHookEvents {
		command := shellQuote(exe) + " " + Command + " " + CodexTarget + " " + CodexEventFlag + " " + event
		fmt.Fprintf(&b, "[[hooks.%s]]\n[[hooks.%s.hooks]]\ntype = \"command\"\ncommand = \"%s\"\n", event, event, tomlEscape(command))
	}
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

// checkNoConflict refuses a config the block could make invalid: it accepts hooks only in the forms that join the block, and
// refuses in doubt, since a wrong guess would make codex fail to start.
func checkNoConflict(content string) error {
	table := ""
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(stripComment(raw))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			table = strings.Join(strings.Fields(line), "")
			if !allowedHookHeader(table) {
				return ErrCodexConfigConflict
			}
			continue
		}
		key, _, found := strings.Cut(line, "=")
		key = strings.Trim(strings.Join(strings.Fields(key), ""), `"'`)
		if !found || strings.HasPrefix(key, "hooks") || (table == "[hooks]" && slices.Contains(codexHookEvents, key)) {
			return ErrCodexConfigConflict
		}
	}
	return nil
}

// allowedHookHeader reports whether a table header (spaces removed) may stay next to the block.
func allowedHookHeader(header string) bool {
	if !strings.HasPrefix(header, "[hooks") && !strings.HasPrefix(header, "[[hooks") {
		return true
	}
	if header == "[hooks]" || strings.HasPrefix(header, "[hooks.state.") {
		return true
	}
	for _, event := range codexHookEvents {
		if header == "[[hooks."+event+"]]" || header == "[[hooks."+event+".hooks]]" {
			return true
		}
	}
	return false
}

// stripComment cuts a TOML line at its comment: a # outside a quoted string.
func stripComment(line string) string {
	quoted := false
	for i, r := range line {
		switch {
		case r == '"':
			quoted = !quoted
		case r == '#' && !quoted:
			return line[:i]
		}
	}
	return line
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
