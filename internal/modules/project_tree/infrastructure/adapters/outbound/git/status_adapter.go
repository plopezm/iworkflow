// Package git reads and changes the state of a project through the git CLI, using internal/core/gitx.
// Paths handed to git are validated first and passed as literal pathspecs.
//
//nolint:wrapcheck // Domain errors are returned unwrapped: their text is user-visible and must stay identical to the Rust version.
package git

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"iworkflow/internal/core/gitx"
	treeerrors "iworkflow/internal/modules/project_tree/domain/errors"
	"iworkflow/internal/modules/project_tree/domain/models"
	"iworkflow/internal/modules/project_tree/domain/ports/outbound"
)

// StatusAdapter reads and changes git state with the git CLI.
type StatusAdapter struct{}

var _ outbound.GitStatusPort = (*StatusAdapter)(nil)

// NewStatusAdapter builds the adapter.
func NewStatusAdapter() *StatusAdapter {
	return &StatusAdapter{}
}

// Changes returns the paths under root that differ from HEAD, relative to root. It is empty when
// root is not inside a git repository. When root is a container of repositories (see containerRepos),
// each child repository is reported in directory-name order, with its paths prefixed by its folder.
func (a *StatusAdapter) Changes(ctx context.Context, root string) ([]models.GitChange, error) {
	children, ok := containerRepos(root)
	if !ok {
		return repoChanges(ctx, root)
	}
	return collectChildren(ctx, root, children, childChanges, func(child string, change models.GitChange) models.GitChange {
		change.Path = childPath(child, change.Path)
		return change
	})
}

// repoChanges returns the changes of the single repository that holds root, relative to root. Outside
// a repository it is empty.
func repoChanges(ctx context.Context, root string) ([]models.GitChange, error) {
	changes, err := statusChanges(ctx, root)
	var refused gitRefused
	if errors.As(err, &refused) {
		return []models.GitChange{}, nil
	}
	return changes, err
}

// childChanges returns the changes of a child repository. Unlike repoChanges, git refusing the folder
// is an error: a child has a .git entry, so git is expected to read it.
func childChanges(ctx context.Context, dir string) ([]models.GitChange, error) {
	changes, err := statusChanges(ctx, dir)
	var refused gitRefused
	if errors.As(err, &refused) {
		return nil, treeerrors.IO(refused.stderr)
	}
	return changes, err
}

// statusChanges runs git status on the repository that holds root. It returns gitRefused when git
// refuses root.
func statusChanges(ctx context.Context, root string) ([]models.GitChange, error) {
	prefix, err := runGit(ctx, root, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	if !prefix.Success {
		return nil, gitRefused{stderr: prefix.Stderr}
	}
	status, err := runGit(ctx, root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	if !status.Success {
		return nil, gitRefused{stderr: status.Stderr}
	}
	return parseStatus(status.Stdout, strings.TrimSpace(prefix.Stdout)), nil
}

// BaseContent returns the HEAD version of relative, or nil when git does not know the file.
func (a *StatusAdapter) BaseContent(ctx context.Context, root string, relative string) (*string, error) {
	if err := models.ValidateRelative(relative); err != nil {
		return nil, err
	}
	if children, ok := containerRepos(root); ok {
		return a.baseContentContainer(ctx, root, children, relative)
	}
	shown, err := runGit(ctx, root, "show", "HEAD:./"+relative)
	if err != nil {
		return nil, err
	}
	if !shown.Success {
		return nil, nil
	}
	content := shown.Stdout
	return &content, nil
}

// Stage adds paths to the index; no paths means the whole project. For a container, each path is
// routed to its child repository (see container_write.go).
func (a *StatusAdapter) Stage(ctx context.Context, root string, paths []string) error {
	if children, ok := containerRepos(root); ok {
		return writeContainer(ctx, root, children, paths, a.Stage)
	}
	args, err := pathspecCommand([]string{"add", "-A"}, paths)
	if err != nil {
		return err
	}
	return runIndexCommand(ctx, root, args)
}

// Unstage removes paths from the index and keeps the working tree; no paths means the whole project.
func (a *StatusAdapter) Unstage(ctx context.Context, root string, paths []string) error {
	if children, ok := containerRepos(root); ok {
		return writeContainer(ctx, root, children, paths, a.Unstage)
	}
	args, err := pathspecCommand([]string{"reset", "-q"}, paths)
	if err != nil {
		return err
	}
	return runIndexCommand(ctx, root, args)
}

// Discard reverts paths to HEAD and deletes the ones HEAD does not know (untracked, newly added or
// renamed files). An empty list is invalid: there is no "discard everything" default.
//
// Every path is checked against the current changes before git is touched, so an invalid or unknown
// path fails the whole request without changing anything. The git steps themselves cannot be atomic;
// when one fails the others still run and their errors are joined, and the caller shows what is left.
func (a *StatusAdapter) Discard(ctx context.Context, root string, paths []string) error {
	if children, ok := containerRepos(root); ok {
		return a.discardContainer(ctx, root, children, paths)
	}
	plan, err := a.planDiscard(ctx, root, paths)
	if err != nil {
		return err
	}
	var failures []error
	if len(plan.restore) > 0 {
		failures = append(failures, runPathspec(ctx, root, []string{"restore", "--source=HEAD", "--staged", "--worktree"}, plan.restore))
	}
	if len(plan.indexed) > 0 {
		failures = append(failures, runPathspec(ctx, root, []string{"rm", "-f", "-q"}, plan.indexed))
	}
	if len(plan.untracked) > 0 {
		failures = append(failures, runPathspec(ctx, root, []string{"clean", "-f", "-q"}, plan.untracked))
	}
	return errors.Join(failures...)
}

// discardPlan groups the paths of a discard by the git command that handles them.
type discardPlan struct {
	// restore go back to HEAD in index and working tree.
	restore []string
	// indexed are new files the index already holds (added, renamed): `git rm`.
	indexed []string
	// untracked are files git does not know: `git clean`.
	untracked []string
}

// planDiscard validates paths and classifies them by their current change. It does not mutate.
func (a *StatusAdapter) planDiscard(ctx context.Context, root string, paths []string) (discardPlan, error) {
	if len(paths) == 0 {
		return discardPlan{}, treeerrors.InvalidPath("")
	}
	for _, path := range paths {
		if path == "" {
			return discardPlan{}, treeerrors.InvalidPath(path)
		}
		if err := models.ValidateRelative(path); err != nil {
			return discardPlan{}, err
		}
	}
	changes, err := a.Changes(ctx, root)
	if err != nil {
		return discardPlan{}, err
	}
	kinds := make(map[string]models.GitChangeKind, len(changes))
	for _, change := range changes {
		// A path git reports twice keeps its tracked kind: an untracked entry must never turn a
		// tracked file into a deletion.
		if previous, seen := kinds[change.Path]; seen && change.Kind == models.GitChangeUntracked && previous != models.GitChangeUntracked {
			continue
		}
		kinds[change.Path] = change.Kind
	}
	var plan discardPlan
	seen := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if _, dup := seen[path]; dup {
			continue
		}
		seen[path] = struct{}{}
		kind, known := kinds[path]
		if !known {
			return discardPlan{}, treeerrors.PathNotFound(path)
		}
		switch kind {
		case models.GitChangeUntracked:
			plan.untracked = append(plan.untracked, path)
		case models.GitChangeAdded:
			plan.indexed = append(plan.indexed, path)
		case models.GitChangeRenamed:
			plan.indexed = append(plan.indexed, path)
			origin, err := a.renameOrigin(ctx, root, path)
			if err != nil {
				return discardPlan{}, err
			}
			if origin != "" {
				plan.restore = append(plan.restore, origin)
			}
		case models.GitChangeModified, models.GitChangeDeleted, models.GitChangeConflicted:
			plan.restore = append(plan.restore, path)
		}
	}
	return plan, nil
}

// runPathspec runs one git command on literal pathspecs.
func runPathspec(ctx context.Context, root string, command []string, paths []string) error {
	args, err := pathspecCommand(command, paths)
	if err != nil {
		return err
	}
	return runIndexCommand(ctx, root, args)
}

// renameOrigin returns the path a staged rename came from (relative to root), or "" when git
// reports none. Discarding the new name must also bring the old file back.
func (a *StatusAdapter) renameOrigin(ctx context.Context, root string, renamed string) (string, error) {
	diff, err := runGit(ctx, root, "diff", "--cached", "--relative", "-M", "--name-status", "-z", "HEAD")
	if err != nil {
		return "", err
	}
	if !diff.Success {
		return "", treeerrors.IO(diff.Stderr)
	}
	fields := nonEmptyFields(diff.Stdout)
	for i := 0; i+2 < len(fields); i++ {
		if strings.HasPrefix(fields[i], "R") && fields[i+2] == renamed {
			return fields[i+1], nil
		}
	}
	return "", nil
}

// Commit records the index with message. It fails when nothing is staged. For a container, every
// child repository with staged changes is committed with the same message (see container_write.go).
func (a *StatusAdapter) Commit(ctx context.Context, root string, message string) error {
	if children, ok := containerRepos(root); ok {
		return commitContainer(ctx, root, children, message)
	}
	return commitRepo(ctx, root, message)
}

// commitRepo records the index of the single repository that holds root with message.
func commitRepo(ctx context.Context, root string, message string) error {
	output, err := runGit(ctx, root, "commit", "-q", "-m", message)
	if err != nil {
		return err
	}
	if output.Success {
		return nil
	}
	return treeerrors.CommitFailed(commitFailureReason(output.Stderr, output.Stdout))
}

// runGit runs git in dir. Only a failure to start git is an error; a non-zero exit is reported in
// the returned output.
func runGit(ctx context.Context, dir string, args ...string) (gitx.Output, error) {
	output, err := gitx.RunRaw(ctx, dir, args...)
	if err != nil {
		return gitx.Output{}, treeerrors.IO(err.Error())
	}
	return output, nil
}

// runIndexCommand runs an index command that must succeed; its stderr is the error detail.
func runIndexCommand(ctx context.Context, root string, args []string) error {
	output, err := runGit(ctx, root, args...)
	if err != nil {
		return err
	}
	if output.Success {
		return nil
	}
	return treeerrors.IO(output.Stderr)
}

// commitFailureReason says why git commit failed (pure). Git reports "nothing to commit" on stdout
// and other failures on stderr, so the first non-empty text wins.
func commitFailureReason(stderr string, stdout string) string {
	for _, text := range []string{stderr, stdout} {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return trimmed
		}
	}
	return "git commit failed without output"
}

// pathspecCommand builds `git --literal-pathspecs <command> -- <paths>`; no paths means the whole
// project (`.`). Literal pathspecs stop names such as `:(exclude)x` or `*.rs` from being read as
// git magic.
func pathspecCommand(command []string, paths []string) ([]string, error) {
	args := make([]string, 0, len(command)+len(paths)+3)
	args = append(args, "--literal-pathspecs")
	args = append(args, command...)
	args = append(args, "--")
	if len(paths) == 0 {
		return append(args, "."), nil
	}
	for _, path := range paths {
		if path == "" {
			return nil, treeerrors.InvalidPath(path)
		}
		if err := models.ValidateRelative(path); err != nil {
			return nil, err
		}
		args = append(args, path)
	}
	return args, nil
}

// parseStatus parses `git status --porcelain=v1 -z` output into the changes under prefix (pure).
// prefix is the project root inside the repository ("" or "sub/dir/"): paths outside it are
// dropped and the prefix is stripped from the rest.
func parseStatus(output string, prefix string) []models.GitChange {
	fields := nonEmptyFields(output)
	changes := make([]models.GitChange, 0, len(fields))
	for position := 0; position < len(fields); position++ {
		field := fields[position]
		indexColumn, rest, ok := nextRune(field)
		if !ok {
			continue
		}
		worktreeColumn, _, ok := nextRune(rest)
		if !ok {
			continue
		}
		entryPath := pathOf(field)
		// A rename or copy carries its original path as the next field, which is skipped.
		if isRenameOrCopy(indexColumn) || isRenameOrCopy(worktreeColumn) {
			position++
		}
		kind, ok := kindOf(indexColumn, worktreeColumn)
		if !ok {
			continue
		}
		relative, inside := strings.CutPrefix(entryPath, prefix)
		if !inside {
			continue
		}
		changes = append(changes, models.GitChange{
			Path:     strings.TrimRight(relative, "/"),
			Kind:     kind,
			Staged:   indexColumn != ' ' && indexColumn != '?' && indexColumn != '!',
			Unstaged: worktreeColumn != ' ',
		})
	}
	return changes
}

// kindOf maps the two status columns to a change kind (pure). It reports false for ignored and
// clean entries, which are never listed.
func kindOf(indexColumn rune, worktreeColumn rune) (models.GitChangeKind, bool) {
	switch {
	case indexColumn == '?' && worktreeColumn == '?':
		return models.GitChangeUntracked, true
	case (indexColumn == '!' && worktreeColumn == '!') || (indexColumn == ' ' && worktreeColumn == ' '):
		return 0, false
	case (indexColumn == 'D' && worktreeColumn == 'D') || (indexColumn == 'A' && worktreeColumn == 'A') ||
		indexColumn == 'U' || worktreeColumn == 'U':
		return models.GitChangeConflicted, true
	case indexColumn == 'A':
		return models.GitChangeAdded, true
	case isRenameOrCopy(indexColumn) || isRenameOrCopy(worktreeColumn):
		return models.GitChangeRenamed, true
	case indexColumn == 'D' || worktreeColumn == 'D':
		return models.GitChangeDeleted, true
	default:
		return models.GitChangeModified, true
	}
}

// isRenameOrCopy reports whether a status column marks a rename or a copy.
func isRenameOrCopy(column rune) bool {
	return column == 'R' || column == 'C'
}

// nonEmptyFields splits NUL-separated git output and drops the empty fields.
func nonEmptyFields(output string) []string {
	fields := make([]string, 0)
	for _, field := range strings.Split(output, "\x00") {
		if field != "" {
			fields = append(fields, field)
		}
	}
	return fields
}

// nextRune returns the first character of text and the rest of it. It reports false when text is
// empty.
func nextRune(text string) (rune, string, bool) {
	if text == "" {
		return 0, "", false
	}
	first, size := utf8.DecodeRuneInString(text)
	return first, text[size:], true
}

// pathOf returns the path that follows the two status columns and the space. Like the original
// slicing it yields "" when the field is too short or the cut would split a character.
func pathOf(field string) string {
	if len(field) <= 3 || !utf8.RuneStart(field[3]) {
		return ""
	}
	return field[3:]
}
