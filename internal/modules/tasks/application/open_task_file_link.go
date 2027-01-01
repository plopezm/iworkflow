package application

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// maxLinkRelatedProjects bounds the related workspaces that a path of the chat is looked up in. It is the bound the composer
// uses for the related projects of a task.
const maxLinkRelatedProjects int = 10

// TaskFileReader reads a file of a task the way the file panel does. *GetTaskFile satisfies it.
type TaskFileReader interface {
	Execute(ctx context.Context, id models.TaskID, rel string) (models.TaskFileContent, error)
}

// RelatedWorkspaceLister lists the workspaces a task relates to. *ListTaskRelatedProjects satisfies it.
type RelatedWorkspaceLister interface {
	ExecuteUpTo(ctx context.Context, id models.TaskID, limit int) ([]models.WorkspaceRef, error)
}

// OpenTaskFileLink resolves a path of the chat to the file the file panel of the task shows for it. The file must be in the
// worktree of the task (or in one of its repositories) or in a related workspace, and the panel must be able to read it as
// text. It never opens anything and never reads a file outside those roots: a path that is not shown keeps the system
// opener of OpenTaskPath.
type OpenTaskFileLink struct {
	lifecycle *TaskLifecycle
	own       TaskFileReader
	files     outbound.TaskFile
	related   RelatedWorkspaceLister
	home      string
}

// NewOpenTaskFileLink builds the use case. own reads the files of the task, and files reads the files of a related workspace
// under the root of that workspace. home is the home folder that a leading ~ stands for.
func NewOpenTaskFileLink(lifecycle *TaskLifecycle, own TaskFileReader, files outbound.TaskFile, related RelatedWorkspaceLister, home string) *OpenTaskFileLink {
	return &OpenTaskFileLink{lifecycle: lifecycle, own: own, files: files, related: related, home: home}
}

// fileRoot is a folder whose files the panel shows. prefix is the folder that the panel puts before a file of a repository of
// a container task (empty for the worktree of a single-project task). workspaceID is set for a related workspace, whose files
// the panel names by their path inside the workspace.
type fileRoot struct {
	root        string
	prefix      string
	workspaceID string
}

// Execute returns the file that the panel shows for the path, and false when it cannot show it: the path is not inside the
// worktree of the task or a related workspace, the task has no worktree, the file is not readable text (a folder, a binary,
// an oversized file), or the path names a program.
func (u *OpenTaskFileLink) Execute(ctx context.Context, id models.TaskID, raw string) (models.TaskFileLink, bool) {
	task, err := u.lifecycle.Load(ctx, id)
	if err != nil {
		if !errors.Is(err, werrors.NotFound("")) {
			slog.Warn("could not read a task to resolve a link of the chat", "task_id", id.String(), "error", err)
		}
		return models.TaskFileLink{}, false
	}
	if !task.Status.HasWorktree() {
		return models.TaskFileLink{}, false
	}
	own, err := u.ownRoots(ctx, task)
	if err != nil {
		slog.Warn("could not read the repositories of a task to resolve a link of the chat", "task_id", id.String(), "error", err)
		return models.TaskFileLink{}, false
	}
	line := models.OpenPathLine(raw)
	roots := append(append([]fileRoot{}, own...), u.relatedRoots(ctx, id)...)
	for _, path := range u.absolutePaths(raw, own) {
		for _, root := range roots {
			rel, inside := insideRoot(root.root, path)
			if !inside {
				continue
			}
			if link, ok := u.read(ctx, id, root, rel, line); ok {
				return link, true
			}
		}
	}
	return models.TaskFileLink{}, false
}

// ownRoots returns the folders of the task whose files the panel shows: its worktree, or for a container task the worktree
// of each of its repositories, named by their folder.
func (u *OpenTaskFileLink) ownRoots(ctx context.Context, task models.Task) ([]fileRoot, error) {
	repos, container, err := u.lifecycle.TaskRepos(ctx, task)
	if err != nil {
		return nil, err
	}
	if !container {
		return []fileRoot{{root: task.WorktreePath}}, nil
	}
	roots := make([]fileRoot, 0, len(repos))
	for _, repo := range repos {
		roots = append(roots, fileRoot{root: repo.WorktreePath, prefix: repo.Folder()})
	}
	return roots, nil
}

// relatedRoots returns the roots of the related workspaces of the task. A list that cannot be read leaves them out: the
// worktree of the task still answers.
func (u *OpenTaskFileLink) relatedRoots(ctx context.Context, id models.TaskID) []fileRoot {
	refs, err := u.related.ExecuteUpTo(ctx, id, maxLinkRelatedProjects)
	if err != nil {
		slog.Warn("could not read the related projects of a task to resolve a link of the chat", "task_id", id.String(), "error", err)
		return nil
	}
	roots := make([]fileRoot, 0, len(refs))
	for _, ref := range refs {
		if ref.Path == "" || ref.ID == "" {
			continue
		}
		roots = append(roots, fileRoot{root: ref.Path, workspaceID: ref.ID})
	}
	return roots
}

// absolutePaths returns the absolute paths that a chat path can name. An absolute or home path names one; a relative path
// names one per repository of the task, in their order, so the first repository that holds the file wins.
func (u *OpenTaskFileLink) absolutePaths(raw string, own []fileRoot) []string {
	if !models.IsRelativeOpenPath(raw) {
		path, err := models.ResolveOpenPath(raw, "", u.home)
		if err != nil {
			return nil
		}
		return []string{path}
	}
	paths := make([]string, 0, len(own))
	for _, root := range own {
		path, err := models.ResolveOpenPath(raw, root.root, u.home)
		if err == nil {
			paths = append(paths, path)
		}
	}
	return paths
}

// read asks the panel's reader for the file, and names it when the reader answers. A failure means the panel cannot show it.
func (u *OpenTaskFileLink) read(ctx context.Context, id models.TaskID, root fileRoot, rel string, line int) (models.TaskFileLink, bool) {
	if root.workspaceID != "" {
		if _, err := u.files.Read(ctx, root.root, rel); err != nil {
			return models.TaskFileLink{}, false
		}
		return models.TaskFileLink{WorkspaceID: root.workspaceID, Path: rel, Line: line}, true
	}
	panelPath := rel
	if root.prefix != "" {
		panelPath = root.prefix + "/" + rel
	}
	if _, err := u.own.Execute(ctx, id, panelPath); err != nil {
		return models.TaskFileLink{}, false
	}
	return models.TaskFileLink{Path: panelPath, Line: line}, true
}

// insideRoot returns the path of path inside root, with forward slashes. A path that is the root itself, or that leaves it,
// is not inside.
func insideRoot(root string, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}
