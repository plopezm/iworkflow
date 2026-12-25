package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/domain/models"
)

// readSchema is the JSON Schema of the read arguments.
const readSchema string = `{"type":"object","properties":{"path":{"type":"string","description":"File to read: relative to the bot's directory, or absolute. A path outside the directory needs the user's permission."},"offset":{"type":"integer","minimum":1,"description":"First line to show, 1-based."},"limit":{"type":"integer","minimum":1,"maximum":2000,"description":"Lines to show, at most 2000."}},"required":["path"]}`

// writeSchema is the JSON Schema of the write arguments.
const writeSchema string = `{"type":"object","properties":{"path":{"type":"string","description":"File to create or replace: relative to the bot's directory, or absolute. Parent directories are created inside the directory."},"content":{"type":"string","description":"The whole new content of the file, at most 1 MiB."}},"required":["path","content"]}`

// editSchema is the JSON Schema of the edit arguments.
const editSchema string = `{"type":"object","properties":{"path":{"type":"string","description":"Existing file to change: relative to the bot's directory, or absolute."},"old":{"type":"string","description":"Exact text to replace. Must occur once, unless replace_all is true."},"new":{"type":"string","description":"Replacement text; may be empty to delete old."},"replace_all":{"type":"boolean","description":"Replace every occurrence of old instead of requiring exactly one."}},"required":["path","old","new"]}`

// fileAccess is what the file tools of one bot share: the guard, the bot's id as the actor, and the root lookup.
type fileAccess struct {
	actor string
	guard *guard.Guard
	roots guard.RootLookup
	// edits serializes edit and write per file, so a write cannot land between the read and the write of an edit; it is
	// shared by every bot.
	edits *pathLocks
}

// target is a path the guard allowed, with its real location. inside is true when the location lies in the bot's
// directory; only then is the confined path used, and otherwise the grant covers the file.
type target struct {
	root   string
	real   string
	inside bool
}

// allow authorizes one file action on path and returns the target. Every path goes through the guard first: a
// relative path resolves against the bot's directory; a path outside it needs an assigned workspace (read, and write or
// edit when the workspace is writable) or a grant. The guard's refusal is turned into the message the model reads.
func (a fileAccess) allow(ctx context.Context, action guard.Action, path string) (target, error) {
	root, err := a.roots(ctx, a.actor)
	if err != nil {
		return target{}, fmt.Errorf("find the bot's directory: %w", err)
	}
	path = fromSandboxPath(root, path)
	// The path is resolved once. The guard judges that real path and every later step acts on that same real path, so
	// a link swapped in between cannot make the guard authorize one location and the tool touch another.
	real, err := guard.RealPath(root, path)
	if err != nil {
		return target{}, relativeTo(root, fmt.Errorf("resolve %s: %w", path, err))
	}
	// The guard names the root that confines the target: the bot's directory or an assigned workspace. The access uses that
	// same root, so the decision and the access cannot disagree. An empty root means a grant covers the file alone.
	confining, err := a.guard.AuthorizeIn(ctx, guard.Request{Actor: a.actor, Action: action, Target: real})
	if err != nil {
		return target{}, pathDenial(err, path)
	}
	if confining == "" {
		return target{root: root, real: real, inside: false}, nil
	}
	return target{root: confining, real: real, inside: true}, nil
}

// pathDenial is the model-facing error for a path the guard did not allow.
func pathDenial(err error, path string) error {
	var required *guard.PermissionRequiredError
	if errors.As(err, &required) {
		return fmt.Errorf("%s is outside this bot's directory: the user was asked for permission (pending request %s); do not retry this path in a loop", path, required.PendingID)
	}
	if errors.Is(err, guard.ErrProtected) {
		return fmt.Errorf("access to %s is refused: it is the app's own data, which no bot reaches; do not retry it", path)
	}
	if errors.Is(err, guard.ErrDenied) {
		return fmt.Errorf("access to %s was denied: it is outside this bot's directory and the user refused it, or it cannot be reached; do not retry it", path)
	}
	return fmt.Errorf("check permission for %s: %w", path, err)
}

// open opens the allowed target: inside the directory through the confined open, outside it through the granted one.
func (t target) open(flag int) (*os.File, error) {
	var (
		file *os.File
		err  error
	)
	if t.inside {
		file, err = guard.Open(t.root, t.real, flag, 0)
	} else {
		file, err = guard.OpenGranted(t.real, flag, 0)
	}
	if err != nil {
		return nil, relativeTo(t.root, fmt.Errorf("open %s: %w", t.real, err))
	}
	return file, nil
}

// write replaces the allowed target with data, atomically.
func (t target) write(data []byte) error {
	var err error
	if t.inside {
		err = guard.WriteFileAtomic(t.root, t.real, data, defaultFileMode)
	} else {
		err = guard.WriteGranted(t.real, data, defaultFileMode)
	}
	if err != nil {
		return relativeTo(t.root, fmt.Errorf("write %s: %w", t.real, err))
	}
	return nil
}

// newReadTool offers read: numbered lines of a text file, capped, with offset and limit.
func newReadTool(access fileAccess) *botTool {
	return &botTool{
		name:        nameRead,
		description: "Read a text file. Returns numbered lines; at most 2000 lines or 64 KiB per call. Use offset and limit to continue. Binary files are refused.",
		toolset:     models.ToolFS,
		schema:      json.RawMessage(readSchema),
		run: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Path   string `json:"path"`
				Offset *int   `json:"offset"`
				Limit  *int   `json:"limit"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if in.Path == "" {
				return "", errors.New("path is required")
			}
			offset := 1
			if in.Offset != nil {
				if *in.Offset < 1 {
					return "", errors.New("offset must be at least 1")
				}
				offset = *in.Offset
			}
			limit := maxReadLines
			if in.Limit != nil {
				if *in.Limit < 1 {
					return "", errors.New("limit must be at least 1")
				}
				limit = min(*in.Limit, maxReadLines)
			}
			tgt, err := access.allow(ctx, guard.ActionRead, in.Path)
			if err != nil {
				return "", err
			}
			file, err := tgt.open(os.O_RDONLY)
			if err != nil {
				return "", err
			}
			defer func() { _ = file.Close() }()
			info, err := file.Stat()
			if err != nil {
				return "", fmt.Errorf("inspect %s: %w", in.Path, err)
			}
			if !info.Mode().IsRegular() {
				return "", fmt.Errorf("%s is not a regular file (directories, pipes and devices cannot be read)", in.Path)
			}
			reader := bufio.NewReaderSize(file, maxReadBytes)
			if err := refuseBinary(reader, in.Path); err != nil {
				return "", err
			}
			return readLines(reader, offset, limit)
		},
	}
}

// refuseBinary returns an error when the first bytes of the file hold a NUL byte, which text files do not.
func refuseBinary(reader *bufio.Reader, path string) error {
	head, err := reader.Peek(binarySniffBytes)
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return fmt.Errorf("%s is a binary file; read only shows text files", path)
	}
	return nil
}

// readLines writes the lines from offset (1-based), at most limit lines and maxReadBytes bytes, as "N<TAB>text". When
// it stops before the end of the file it says where to continue.
func readLines(reader *bufio.Reader, offset int, limit int) (string, error) {
	var out strings.Builder
	line, shown, last := 0, 0, 0
	more := false
	for {
		text, eof, err := nextLine(reader)
		if err != nil {
			return "", err
		}
		if eof && text == "" {
			break
		}
		line++
		if line < offset {
			continue
		}
		if shown >= limit {
			more = true
			break
		}
		entry := strconv.Itoa(line) + "\t" + text + "\n"
		if out.Len()+len(entry) > maxReadBytes {
			more = true
			break
		}
		out.WriteString(entry)
		shown++
		last = line
		if eof {
			break
		}
	}
	switch {
	case shown == 0 && line == 0:
		return "(empty file)", nil
	case shown == 0:
		return fmt.Sprintf("offset %d is past the end of the file, which has %d lines", offset, line), nil
	}
	if more {
		fmt.Fprintf(&out, "[truncated: showed lines %d-%d; continue with offset=%d]\n", offset, last, last+1)
	}
	return out.String(), nil
}

// nextLine reads one line without its line break, cut at maxLineBytes. eof reports that no line break followed it.
func nextLine(reader *bufio.Reader) (string, bool, error) {
	var buf []byte
	cut := false
	for {
		chunk, err := reader.ReadSlice('\n')
		if !cut {
			room := maxLineBytes - len(buf)
			if len(chunk) > room {
				buf = append(buf, chunk[:room]...)
				cut = true
			} else {
				buf = append(buf, chunk...)
			}
		}
		switch {
		case err == nil:
			text := strings.TrimSuffix(strings.TrimSuffix(string(buf), "\n"), "\r")
			if cut {
				text += " [line cut]"
			}
			return text, false, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			text := string(buf)
			if cut {
				text += " [line cut]"
			}
			return text, true, nil
		default:
			return "", false, fmt.Errorf("read file: %w", err)
		}
	}
}

// newWriteTool offers write: creates or replaces a file atomically, with a size cap.
func newWriteTool(access fileAccess) *botTool {
	return &botTool{
		name:        nameWrite,
		description: "Create or replace a file with the given content. Parent directories inside the bot's directory are created. Writes are atomic.",
		toolset:     models.ToolFS,
		schema:      json.RawMessage(writeSchema),
		run: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Path    string  `json:"path"`
				Content *string `json:"content"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if in.Path == "" {
				return "", errors.New("path is required")
			}
			if in.Content == nil {
				return "", errors.New("content is required (use an empty string for an empty file)")
			}
			if len(*in.Content) > maxFileBytes {
				return "", fmt.Errorf("content is %d bytes; the limit is 1 MiB", len(*in.Content))
			}
			tgt, err := access.allow(ctx, guard.ActionWrite, in.Path)
			if err != nil {
				return "", err
			}
			data := []byte(*in.Content)
			defer access.edits.lock(tgt.real)()
			if err := tgt.write(data); err != nil {
				return "", err
			}
			return fmt.Sprintf("wrote %d bytes to %s", len(data), in.Path), nil
		},
	}
}

// newEditTool offers edit: replaces exact text in a file. It fails, and changes nothing, unless the text matches once
// or replace_all is set.
func newEditTool(access fileAccess) *botTool {
	return &botTool{
		name:        nameEdit,
		description: "Replace exact text in an existing file. old must occur exactly once unless replace_all is true; otherwise nothing changes.",
		toolset:     models.ToolFS,
		schema:      json.RawMessage(editSchema),
		run: func(ctx context.Context, args json.RawMessage) (string, error) {
			var in struct {
				Path       string  `json:"path"`
				Old        *string `json:"old"`
				New        *string `json:"new"`
				ReplaceAll bool    `json:"replace_all"`
			}
			if err := decodeArgs(args, &in); err != nil {
				return "", err
			}
			if in.Path == "" {
				return "", errors.New("path is required")
			}
			if in.Old == nil || *in.Old == "" {
				return "", errors.New("old must not be empty")
			}
			if in.New == nil {
				return "", errors.New("new is required (use an empty string to delete old)")
			}
			tgt, err := access.allow(ctx, guard.ActionEdit, in.Path)
			if err != nil {
				return "", err
			}
			defer access.edits.lock(tgt.real)()
			text, err := readForEdit(tgt, in.Path)
			if err != nil {
				return "", err
			}
			count := strings.Count(text, *in.Old)
			switch {
			case count == 0:
				return "", fmt.Errorf("old text was not found in %s; the file is unchanged", in.Path)
			case count > 1 && !in.ReplaceAll:
				return "", fmt.Errorf("old text matches %d places in %s; add context to make it unique, or set replace_all; the file is unchanged", count, in.Path)
			}
			replaced := strings.Replace(text, *in.Old, *in.New, 1)
			replacements := 1
			if in.ReplaceAll {
				replaced = strings.ReplaceAll(text, *in.Old, *in.New)
				replacements = count
			}
			if len(replaced) > maxFileBytes {
				return "", fmt.Errorf("the edited file would be %d bytes; the limit is 1 MiB", len(replaced))
			}
			if err := tgt.write([]byte(replaced)); err != nil {
				return "", err
			}
			return fmt.Sprintf("replaced %d occurrence(s) in %s", replacements, in.Path), nil
		},
	}
}

// readForEdit reads the whole target for an edit. It refuses files over the size cap and binary files.
func readForEdit(tgt target, path string) (string, error) {
	file, err := tgt.open(os.O_RDONLY)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("inspect %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", path)
	}
	if info.Size() > int64(maxFileBytes) {
		return "", fmt.Errorf("%s is %d bytes; edit works on files up to 1 MiB", path, info.Size())
	}
	data, err := io.ReadAll(io.LimitReader(file, int64(maxFileBytes)+1))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > maxFileBytes {
		return "", fmt.Errorf("%s is larger than 1 MiB; edit refuses it", path)
	}
	if bytes.IndexByte(data[:min(len(data), binarySniffBytes)], 0) >= 0 {
		return "", fmt.Errorf("%s is a binary file; edit only changes text files", path)
	}
	return string(data), nil
}

// fromSandboxPath maps a path under the directory's fixed sandbox mount to the same place in the bot's directory. A
// command in the sandbox sees the directory there, so the model may give that spelling to a file tool. The path is
// still judged by the guard like any other.
func fromSandboxPath(root, path string) string {
	return aliasMount(root, guard.SandboxRoot, path)
}

// aliasMount rewrites a path under mount into root, unless the host has something at mount: a real path is never
// hidden by the alias. Any failure to prove it is absent leaves the path as given.
func aliasMount(root, mount, path string) string {
	rest, under := strings.CutPrefix(path, mount)
	if !under || (rest != "" && !strings.HasPrefix(rest, "/")) {
		return path
	}
	if _, err := os.Lstat(mount); !errors.Is(err, os.ErrNotExist) {
		return path
	}
	return filepath.Join(root, rest)
}
