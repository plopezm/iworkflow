package models

import "github.com/google/uuid"

// WorkspaceTarget is a workspace resolved to open a terminal: its name and color (snapshots) and its
// working directory. Color is a palette key; empty means no color.
type WorkspaceTarget struct {
	Name  string
	Color string
	Path  string
}

// TaskTarget is a task resolved to open a terminal: the workspace it belongs to, its title
// (snapshot) and its working directory (the worktree). NodeID is the irelay node the task runs on; empty means this
// PC, and a task on a node has no local Path. NodePath is then the worktree on the node, relative to the node's root,
// with forward slashes, as the node expects it.
type TaskTarget struct {
	WorkspaceID uuid.UUID
	Name        string
	Path        string
	NodeID      string
	NodePath    string
}
