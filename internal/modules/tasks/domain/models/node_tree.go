package models

// NodeTreeEntry is one child of a folder of a task worktree that lives on an irelay node. Path is relative to the worktree,
// with forward slashes; Directory tells a folder from a file.
type NodeTreeEntry struct {
	Name      string
	Path      string
	Directory bool
}
