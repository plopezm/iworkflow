package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"iworkflow/internal/core/gitx"
	"iworkflow/internal/core/guard"
)

const (
	// maxKnowledgeFileBytes is the most of one file a file source keeps; a longer file is cut to it, and the cut is said.
	maxKnowledgeFileBytes int64 = 64 << 10
	// maxKnowledgeFolderFiles is how many files a folder source keeps.
	maxKnowledgeFolderFiles int = 200
	// maxKnowledgeFolderBytes is the most text a folder source reads in all.
	maxKnowledgeFolderBytes int64 = 1 << 20
	// maxKnowledgeFolderEntries bounds the entries a folder is listed and walked with.
	maxKnowledgeFolderEntries int = 20000
	// knowledgeSniffBytes is how much of a file is checked for binary content (a NUL byte).
	knowledgeSniffBytes int = 8000
)

// errNoPrompt is what the guard that reads for knowledge returns for a path that needs the user's permission.
var errNoPrompt = errors.New("it needs the user's permission, and knowledge does not ask for it")

// noPromptStore is the permission store of the guard that reads files for knowledge sources. It keeps the store's decisions and
// requests, but it reports no grant, consumes none and records no request: a path outside the bot's directory and the workspaces
// assigned to it is refused, and nothing waits for the user.
type noPromptStore struct {
	guard.PermissionStore
}

// Find reports no grant: a source reads only inside the bot's directory and the assigned workspaces.
func (noPromptStore) Find(context.Context, string, guard.Action, string) (guard.Grant, bool, error) {
	return guard.Grant{}, false, nil
}

// Consume reports that no one-time grant was consumed, since there is none.
func (noPromptStore) Consume(context.Context, string) (bool, error) { return false, nil }

// RequestPermission refuses: knowledge never starts a request for the user.
func (noPromptStore) RequestPermission(context.Context, guard.Request) (guard.PendingID, error) {
	return "", errNoPrompt
}

// NoPromptPermissions wraps the permission store of the guard that reads files for knowledge sources (see noPromptStore).
func NoPromptPermissions(store guard.PermissionStore) guard.PermissionStore {
	return noPromptStore{PermissionStore: store}
}

// sourceText is the text of a file or a folder source, with its locator and what was left out or cut, in words.
type sourceText struct {
	locator string
	text    string
	files   int
	notes   []string
}

// allowedRead authorizes a read of path through the file tools' own path rules (see fileAccess.allow). The guard refuses a path
// outside the bot's directory and the workspaces assigned to it, and never asks.
func allowedRead(ctx context.Context, access fileAccess, path string) (target, error) {
	t, err := access.allow(ctx, guard.ActionRead, path)
	if err != nil {
		return target{}, fmt.Errorf("%s cannot be read as knowledge: knowledge reads only inside this bot's directory and the workspaces assigned to it, and does not ask for permission (%w)", path, err)
	}
	if !t.inside {
		return target{}, fmt.Errorf("%s cannot be read as knowledge: knowledge reads only inside this bot's directory and the workspaces assigned to it, and does not ask for permission", path)
	}
	return t, nil
}

// readFileSource reads one file as the text of a file source. The file must be allowed and not protected; a longer file is cut.
func readFileSource(ctx context.Context, access fileAccess, path string) (sourceText, error) {
	t, err := allowedRead(ctx, access, path)
	if err != nil {
		return sourceText{}, err
	}
	rel, err := filepath.Rel(t.root, t.real)
	if err != nil {
		return sourceText{}, fmt.Errorf("relate %s to the bot's directory: %w", path, err)
	}
	if guard.SecretPath(rel) {
		return sourceText{}, fmt.Errorf("%s is a protected file and is never ingested", path)
	}
	info, err := os.Stat(t.real)
	if err != nil {
		return sourceText{}, fmt.Errorf("read %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return sourceText{}, fmt.Errorf("%s is not a regular file", path)
	}
	text, longer, ok, err := readKnowledgeText(t, maxKnowledgeFileBytes)
	if err != nil {
		return sourceText{}, fmt.Errorf("read %s: %w", path, err)
	}
	if !ok {
		return sourceText{}, fmt.Errorf("%s is binary or not UTF-8 text", path)
	}
	source := sourceText{locator: t.real, text: text, files: 1}
	if longer {
		source.notes = append(source.notes, fmt.Sprintf("the file was cut: only the first %d KiB were read", maxKnowledgeFileBytes>>10))
	}
	return source, nil
}

// folderReport counts what a folder source left out, and where its reading stopped.
type folderReport struct {
	protected, binary, large, other int
	cutFiles, cutBytes, cutEntries  bool
	inRepo                          bool
}

// notes says what the folder left out or cut, in words the model and the user read.
func (r folderReport) notes() []string {
	var notes []string
	if r.inRepo {
		notes = append(notes, "files ignored by git are not read")
	}
	if r.protected > 0 {
		notes = append(notes, fmt.Sprintf("%d protected files left out", r.protected))
	}
	if r.binary > 0 {
		notes = append(notes, fmt.Sprintf("%d binary or non-UTF-8 files left out", r.binary))
	}
	if r.large > 0 {
		notes = append(notes, fmt.Sprintf("%d files over %d KiB left out", r.large, maxKnowledgeFileBytes>>10))
	}
	if r.other > 0 {
		notes = append(notes, fmt.Sprintf("%d links and special files left out", r.other))
	}
	if r.cutFiles {
		notes = append(notes, fmt.Sprintf("only the first %d files were read", maxKnowledgeFolderFiles))
	}
	if r.cutBytes {
		notes = append(notes, fmt.Sprintf("the folder was cut at %d MiB of text", maxKnowledgeFolderBytes>>20))
	}
	if r.cutEntries {
		notes = append(notes, fmt.Sprintf("the walk stopped after %d entries", maxKnowledgeFolderEntries))
	}
	return notes
}

// readFolderSource reads a folder as the text of a folder source: each file under its path, in order. The folder must be allowed
// and not protected. The files are those git does not ignore when the folder is in a repository; otherwise every file, without
// links and .git folders. Each bound is counted and reported, never silently dropped.
func readFolderSource(ctx context.Context, access fileAccess, path string) (sourceText, error) {
	t, err := allowedRead(ctx, access, path)
	if err != nil {
		return sourceText{}, err
	}
	rel, err := filepath.Rel(t.root, t.real)
	if err != nil {
		return sourceText{}, fmt.Errorf("relate %s to the bot's directory: %w", path, err)
	}
	info, err := os.Stat(t.real)
	if err != nil {
		return sourceText{}, fmt.Errorf("read %s: %w", path, err)
	}
	if !info.IsDir() {
		return sourceText{}, fmt.Errorf("%s is not a folder", path)
	}
	names, report, err := folderFiles(ctx, t.real)
	if err != nil {
		return sourceText{}, fmt.Errorf("list %s: %w", path, err)
	}
	var b strings.Builder
	var total int64
	included := 0
	for _, name := range names {
		if included == maxKnowledgeFolderFiles {
			report.cutFiles = true
			break
		}
		// The protection is judged on the path from the root, so a folder inside .git is protected through its files too.
		if guard.SecretPath(filepath.Join(rel, name)) {
			report.protected++
			continue
		}
		if strings.ContainsAny(name, "\r\n") {
			report.other++
			continue
		}
		file := target{root: t.root, real: filepath.Join(t.real, name), inside: t.inside}
		text, longer, ok, err := readKnowledgeText(file, maxKnowledgeFileBytes)
		switch {
		case err != nil:
			return sourceText{}, fmt.Errorf("read %s: %w", name, err)
		case longer:
			report.large++
			continue
		case !ok:
			report.binary++
			continue
		}
		if total+int64(len(text)) > maxKnowledgeFolderBytes {
			report.cutBytes = true
			break
		}
		total += int64(len(text))
		included++
		fmt.Fprintf(&b, "=== %s ===\n%s\n\n", name, text)
	}
	if included == 0 {
		return sourceText{}, fmt.Errorf("%s holds no text file a source can keep", path)
	}
	return sourceText{locator: t.real, text: b.String(), files: included, notes: report.notes()}, nil
}

// folderFiles lists the files of a folder, relative to it and in order. In a repository these are the files git tracks or does
// not ignore; elsewhere, every regular file outside .git folders. Links and other special entries are counted, not listed.
func folderFiles(ctx context.Context, dir string) ([]string, folderReport, error) {
	var report folderReport
	probe, err := gitx.RunRaw(ctx, dir, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		return nil, report, fmt.Errorf("look for a git repository: %w", err)
	}
	report.inRepo = probe.Success && strings.TrimSpace(probe.Stdout) == "true"
	var names []string
	if report.inRepo {
		listed, err := gitx.RunRaw(ctx, dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
		if err != nil {
			return nil, report, fmt.Errorf("list the files of the repository: %w", err)
		}
		if !listed.Success {
			return nil, report, fmt.Errorf("list the files of the repository: %s", listed.Stderr)
		}
		for _, name := range strings.Split(listed.Stdout, "\x00") {
			if name == "" || strings.HasSuffix(name, "/") {
				continue
			}
			if len(names) == maxKnowledgeFolderEntries {
				report.cutEntries = true
				break
			}
			info, err := os.Lstat(filepath.Join(dir, name))
			if err != nil || !info.Mode().IsRegular() {
				report.other++
				continue
			}
			names = append(names, name)
		}
	} else {
		visited := 0
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if path == dir {
				return err
			}
			if err != nil {
				report.other++
				return nil
			}
			visited++
			if visited > maxKnowledgeFolderEntries {
				report.cutEntries = true
				return fs.SkipAll
			}
			if entry.IsDir() {
				if entry.Name() == ".git" {
					return fs.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() {
				report.other++
				return nil
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return fmt.Errorf("relate %s to the folder: %w", path, err)
			}
			names = append(names, rel)
			return nil
		})
		if err != nil {
			return nil, report, fmt.Errorf("walk the folder: %w", err)
		}
	}
	sort.Strings(names)
	return names, report, nil
}

// readKnowledgeText reads at most limit bytes of the file as text. longer says the file holds more, and then the text is cut to
// whole characters. ok is false when the file is not text: it holds a NUL byte near its start or is not valid UTF-8.
func readKnowledgeText(t target, limit int64) (text string, longer bool, ok bool, err error) {
	file, err := t.open(os.O_RDONLY)
	if err != nil {
		return "", false, false, err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("close %s: %w", t.real, closeErr)
		}
	}()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return "", false, false, fmt.Errorf("read %s: %w", t.real, err)
	}
	if int64(len(data)) > limit {
		longer = true
		data = data[:limit]
		for i := 0; i < utf8.UTFMax && !utf8.Valid(data) && len(data) > 0; i++ {
			data = data[:len(data)-1]
		}
	}
	if bytes.IndexByte(data[:min(len(data), knowledgeSniffBytes)], 0) >= 0 || !utf8.Valid(data) {
		return "", longer, false, nil
	}
	return string(data), longer, true, nil
}
