package models

// Project is an editable project of a task that an application can open: the workspace it belongs to, the name the
// user knows it by and the folder of its worktree. A single-project task has one; a multi-project task has one per
// editable repository. Read-only related projects are never projects of this kind.
type Project struct {
	ID    string
	Label string
	Path  string
}
