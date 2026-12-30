package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"iworkflow/internal/core/guard"
	"iworkflow/internal/modules/bots/application"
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

// sourceText is the text of a file or a folder source, with its locator and what was left out or cut, in words. A file has
// its text; a folder has one item per file it keeps.
type sourceText struct {
	locator string
	text    string
	items   []application.FolderFileText
	notes   []application.KnowledgeNote
}

// kindedError is an error that keeps its words and names its kind, so errors.Is finds the kind (the job's failure code) while the
// text stays the one the model and the logs always read.
type kindedError struct {
	kind error
	err  error
}

func (e kindedError) Error() string   { return e.err.Error() }
func (e kindedError) Unwrap() []error { return []error{e.kind, e.err} }

// kinded names the kind of err.
func kinded(kind error, err error) error { return kindedError{kind: kind, err: err} }

// allowedRead authorizes a read of path through the file tools' own path rules (see fileAccess.allow). The guard refuses a path
// outside the bot's directory and the workspaces assigned to it, and never asks.
func allowedRead(ctx context.Context, access fileAccess, path string) (target, error) {
	t, err := access.allow(ctx, guard.ActionRead, path)
	if err != nil {
		return target{}, kinded(application.ErrSourceRefused, fmt.Errorf("%s cannot be read as knowledge: knowledge reads only inside this bot's directory and the workspaces assigned to it, and does not ask for permission (%w)", path, err))
	}
	if !t.inside {
		return target{}, kinded(application.ErrSourceRefused, fmt.Errorf("%s cannot be read as knowledge: knowledge reads only inside this bot's directory and the workspaces assigned to it, and does not ask for permission", path))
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
		return sourceText{}, kinded(application.ErrSourceProtected, fmt.Errorf("%s is a protected file and is never ingested", path))
	}
	info, err := os.Stat(t.real)
	if err != nil {
		return sourceText{}, fmt.Errorf("read %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return sourceText{}, kinded(application.ErrSourceNotFileOrFolder, fmt.Errorf("%s is not a regular file", path))
	}
	text, longer, ok, err := readKnowledgeText(t, maxKnowledgeFileBytes)
	if err != nil {
		return sourceText{}, fmt.Errorf("read %s: %w", path, err)
	}
	if !ok {
		return sourceText{}, kinded(application.ErrSourceNotText, fmt.Errorf("%s is binary or not UTF-8 text", path))
	}
	source := sourceText{locator: t.real, text: text}
	if longer {
		source.notes = append(source.notes, application.KnowledgeNote{Code: application.NoteFileCut, Limit: int(maxKnowledgeFileBytes >> 10)})
	}
	return source, nil
}

// folderReport counts what a folder source left out, and where its reading stopped.
type folderReport struct {
	protected, binary, large, other, refused int
	missing, unreadable, unreadableDirs      int
	empty                                    int
	cutFiles, cutBytes, cutEntries           bool
	inRepo                                   bool
	aboveRoot                                bool
	// rootName names the root that confines the folder, for the notes: the bot's directory or a workspace.
	rootName string
}

// notes says what the folder left out or cut, as codes: the screens word them in their language, and englishNotes words them for
// the model.
func (r folderReport) notes() []application.KnowledgeNote {
	var notes []application.KnowledgeNote
	if r.inRepo || r.aboveRoot {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteIgnoredByGit})
	}
	if r.aboveRoot {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteOutsideRepo, Root: rootCode(r.rootName)})
	}
	if r.protected > 0 {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteProtectedLeft, Count: r.protected})
	}
	if r.binary > 0 {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteBinaryLeft, Count: r.binary})
	}
	if r.large > 0 {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteLargeLeft, Count: r.large, Limit: int(maxKnowledgeFileBytes >> 10)})
	}
	if r.empty > 0 {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteEmptyLeft, Count: r.empty})
	}
	if r.missing > 0 {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteMissingLeft, Count: r.missing})
	}
	if r.other > 0 {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteOtherLeft, Count: r.other})
	}
	if r.refused > 0 {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteRefusedLeft, Count: r.refused})
	}
	if r.unreadable > 0 {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteUnreadableLeft, Count: r.unreadable})
	}
	if r.unreadableDirs > 0 {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteUnreadableDirsLeft, Count: r.unreadableDirs})
	}
	if r.cutFiles {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteFilesLimit, Limit: maxKnowledgeFolderFiles})
	}
	if r.cutBytes {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteBytesLimit, Limit: int(maxKnowledgeFolderBytes >> 20)})
	}
	if r.cutEntries {
		notes = append(notes, application.KnowledgeNote{Code: application.NoteEntriesLimit, Limit: maxKnowledgeFolderEntries})
	}
	return notes
}

// botRootName is the root name of the bot's own directory, as folderRootName names it.
const botRootName = "the bot's directory"

// rootCode is the code of a root name: the bot's directory, or else the workspace.
func rootCode(rootName string) string {
	if rootName == botRootName {
		return application.RootBot
	}
	return application.RootWorkspace
}

// rootWords is the English name of a root code, as the model's notes read it.
func rootWords(root string) string {
	if root == application.RootBot {
		return botRootName
	}
	return "the workspace"
}

// englishNotes words the notes of a source in English, for the model's tool text. Every code has its words here, and only here.
func englishNotes(notes []application.KnowledgeNote) []string {
	words := make([]string, 0, len(notes))
	for _, note := range notes {
		words = append(words, englishNote(note))
	}
	return words
}

// englishNote words one note in English.
func englishNote(note application.KnowledgeNote) string {
	switch note.Code {
	case application.NoteIgnoredByGit:
		return "files ignored by git are not read"
	case application.NoteOutsideRepo:
		root := rootWords(note.Root)
		return "a git repository above " + root + " is not read: only the .gitignore files inside " + root + " apply"
	case application.NoteProtectedLeft:
		return fmt.Sprintf("%d protected files left out", note.Count)
	case application.NoteBinaryLeft:
		return fmt.Sprintf("%d binary or non-UTF-8 files left out", note.Count)
	case application.NoteLargeLeft:
		return fmt.Sprintf("%d files over %d KiB left out", note.Count, note.Limit)
	case application.NoteEmptyLeft:
		return fmt.Sprintf("%d empty files left out", note.Count)
	case application.NoteMissingLeft:
		return fmt.Sprintf("%d tracked files missing from the folder left out", note.Count)
	case application.NoteOtherLeft:
		return fmt.Sprintf("%d links and special files left out", note.Count)
	case application.NoteRefusedLeft:
		return fmt.Sprintf("%d files the guard refused left out", note.Count)
	case application.NoteUnreadableLeft:
		return fmt.Sprintf("%d files that could not be read left out", note.Count)
	case application.NoteUnreadableDirsLeft:
		return fmt.Sprintf("%d folders that could not be read left out", note.Count)
	case application.NoteFilesLimit:
		return fmt.Sprintf("only the first %d files were read", note.Limit)
	case application.NoteBytesLimit:
		return fmt.Sprintf("the folder was cut at %d MiB of text", note.Limit)
	case application.NoteEntriesLimit:
		return fmt.Sprintf("the walk stopped after %d entries", note.Limit)
	case application.NoteFileCut:
		return fmt.Sprintf("the file was cut: only the first %d KiB were read", note.Limit)
	case application.NoteTextCut:
		return fmt.Sprintf("the text was cut to its first %d characters", note.Limit)
	case application.NoteFilesCut:
		return fmt.Sprintf("%d files cut to their first %d characters", note.Count, note.Limit)
	case application.NoteEmbeddingsKept:
		return "the chunks are kept without embeddings"
	}
	return string(note.Code)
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
		return sourceText{}, kinded(application.ErrSourceNotFileOrFolder, fmt.Errorf("%s is not a folder", path))
	}
	root, err := filepath.EvalSymlinks(t.root)
	if err != nil {
		return sourceText{}, fmt.Errorf("resolve the bot's directory of %s: %w", path, err)
	}
	names, report, err := folderFiles(ctx, root, t.real, folderRootName(ctx, access, root))
	if err != nil {
		return sourceText{}, fmt.Errorf("list %s: %w", path, err)
	}
	var items []application.FolderFileText
	var total int64
	examined := 0
	for _, name := range names {
		// A cancelled run stops reading the folder at once, even when the files it skips are the ones left.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return sourceText{}, fmt.Errorf("read %s: %w", path, ctxErr)
		}
		if len(items) == maxKnowledgeFolderFiles {
			report.cutFiles = true
			break
		}
		// Skipped files count too, so a folder full of them stops at the same bound as a folder full of text.
		examined++
		if examined > maxKnowledgeFolderEntries {
			report.cutEntries = true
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
		// The file is also judged where it resolves: a tracked folder replaced by a link to .git names files inside .git, which
		// the name alone does not show. A file that resolves outside the folder is refused.
		resolved, err := filepath.EvalSymlinks(filepath.Join(t.real, name))
		if err != nil {
			report.other++
			continue
		}
		inside, err := filepath.Rel(t.real, resolved)
		if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
			report.refused++
			continue
		}
		if guard.SecretPath(inside) {
			report.protected++
			continue
		}
		// The guard judges each file on its own, so a file it denies (the data folder, reached through a directory that holds it) is
		// skipped and never read.
		file, err := access.allow(ctx, guard.ActionRead, filepath.Join(t.real, name))
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return sourceText{}, fmt.Errorf("read %s: %w", path, ctxErr)
			}
			report.refused++
			continue
		}
		text, longer, ok, err := readKnowledgeText(file, maxKnowledgeFileBytes)
		switch {
		case err != nil:
			// One file that cannot be read (a hard link, here) is skipped and counted; the rest of the folder is still kept.
			if ctxErr := ctx.Err(); ctxErr != nil {
				return sourceText{}, fmt.Errorf("read %s: %w", path, ctxErr)
			}
			report.unreadable++
			continue
		case longer:
			report.large++
			continue
		case !ok:
			report.binary++
			continue
		case strings.TrimSpace(text) == "":
			report.empty++
			continue
		}
		if total+int64(len(text)) > maxKnowledgeFolderBytes {
			report.cutBytes = true
			break
		}
		total += int64(len(text))
		items = append(items, application.FolderFileText{Name: name, Content: text})
	}
	if len(items) == 0 {
		return sourceText{}, kinded(application.ErrSourceEmpty, fmt.Errorf("%s holds no text file a source can keep", path))
	}
	return sourceText{locator: t.real, items: items, notes: report.notes()}, nil
}

// repositoryGitDir finds the .git folder of the repository that holds dir, looking up from dir. It returns "" when dir is in no
// repository. No repository is read outside root: a repository above root is not read, and aboveRoot says so, so the folder is listed
// as a plain folder. No git folder is followed: a .git file, a link or a linked-worktree redirect (commondir) is refused. A .git folder
// without a HEAD file is no repository, so the lookup goes on.
func repositoryGitDir(root string, dir string) (gitDir string, aboveRoot bool, err error) {
	for d := dir; ; d = filepath.Dir(d) {
		gitPath := filepath.Join(d, ".git")
		info, err := os.Lstat(gitPath)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", false, fmt.Errorf("look for a git repository: %w", err)
		}
		if head, headErr := os.Lstat(filepath.Join(gitPath, "HEAD")); err == nil && (!info.IsDir() || (headErr == nil && head.Mode().IsRegular())) {
			rel, relErr := filepath.Rel(root, d)
			if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", true, nil
			}
			if !info.IsDir() {
				return "", false, fmt.Errorf("%s is not a plain .git folder, and only a plain .git folder is read", gitPath)
			}
			if _, err := os.Lstat(filepath.Join(gitPath, "commondir")); err == nil {
				return "", false, fmt.Errorf("%s redirects to another git folder, and that redirect is refused", gitPath)
			}
			return gitPath, false, nil
		}
		if filepath.Dir(d) == d {
			return "", false, nil
		}
	}
}

// listGitFiles lists, relative to dir, the files git tracks or does not ignore. git gets its git folder and work tree explicitly,
// so it neither discovers nor reads another repository. The environment starts empty, so no GIT_* variable of the host or of the
// repository applies, and the global and system configuration are off. The settings on the command line beat any configuration
// the repository holds: core.fsmonitor is off, so no program it names runs, and no exclude file outside the folder is read.
func listGitFiles(ctx context.Context, gitDir string, workTree string, dir string) (string, error) {
	args := []string{
		"--git-dir=" + gitDir, "--work-tree=" + workTree, "--no-optional-locks",
		"-c", "core.fsmonitor=false", "-c", "core.excludesFile=" + os.DevNull, "-c", "core.untrackedCache=false",
		"ls-files", "-z", "--cached", "--others", "--exclude-standard",
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + os.DevNull, "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		// A partial clone must not fetch a missing object: the repository names the programs a fetch runs.
		"GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none",
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("list the files of the repository: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// emptyGitDir makes a git folder of its own, with no commit and no configuration, so git applies the .gitignore files of a work
// tree without reading any repository. The caller removes it.
func emptyGitDir() (string, error) {
	gitDir, err := os.MkdirTemp("", "knowledge-git-*")
	if err != nil {
		return "", fmt.Errorf("make a git folder for the ignore rules: %w", err)
	}
	for _, sub := range []string{"objects", "refs"} {
		if err := os.Mkdir(filepath.Join(gitDir, sub), 0o700); err != nil {
			return gitDir, fmt.Errorf("make a git folder for the ignore rules: %w", err)
		}
	}
	if err := os.WriteFile(filepath.Join(gitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		return gitDir, fmt.Errorf("make a git folder for the ignore rules: %w", err)
	}
	return gitDir, nil
}

// folderRootName names the root that confines a folder for the notes: the bot's directory, or the workspace the folder lies in.
func folderRootName(ctx context.Context, access fileAccess, root string) string {
	botRoot, err := access.roots(ctx, access.actor)
	if err != nil || filepath.Clean(botRoot) == filepath.Clean(root) {
		return botRootName
	}
	return "the workspace"
}

// folderFiles lists the files of a folder, relative to it and in order. In a repository these are the files git tracks or does
// not ignore; elsewhere, every regular file outside .git folders. Links and other special entries are counted, not listed.
func folderFiles(ctx context.Context, root string, dir string, rootName string) (names []string, report folderReport, err error) {
	gitDir, aboveRoot, err := repositoryGitDir(root, dir)
	if err != nil {
		return nil, report, err
	}
	report.aboveRoot = aboveRoot
	report.rootName = rootName
	report.inRepo = gitDir != ""
	workTree := filepath.Dir(gitDir)
	if aboveRoot {
		own, ownErr := emptyGitDir()
		if own != "" {
			defer func() {
				if removeErr := os.RemoveAll(own); removeErr != nil && err == nil {
					err = fmt.Errorf("remove the git folder of the ignore rules: %w", removeErr)
				}
			}()
		}
		if ownErr != nil {
			return nil, report, ownErr
		}
		gitDir, workTree = own, root
	}
	if gitDir != "" {
		listed, err := listGitFiles(ctx, gitDir, workTree, dir)
		if err != nil {
			return nil, report, err
		}
		// A file in a merge conflict is listed once per stage, so each name is kept once.
		seen := map[string]bool{}
		for _, name := range strings.Split(listed, "\x00") {
			if name == "" || strings.HasSuffix(name, "/") || seen[name] {
				continue
			}
			seen[name] = true
			if len(names) == maxKnowledgeFolderEntries {
				report.cutEntries = true
				break
			}
			info, err := os.Lstat(filepath.Join(dir, name))
			switch {
			case errors.Is(err, fs.ErrNotExist):
				// A tracked file deleted from the work tree is not a link: it is missing.
				report.missing++
				continue
			case err != nil || !info.Mode().IsRegular():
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
				// A subfolder that cannot be listed is an unreadable folder; its files are not in the source.
				if entry != nil && entry.IsDir() {
					report.unreadableDirs++
				} else {
					report.other++
				}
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
