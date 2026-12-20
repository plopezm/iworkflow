package models

// GitChangeKind says how a path differs from git HEAD.
type GitChangeKind uint8

const (
	GitChangeModified GitChangeKind = iota + 1
	GitChangeAdded
	GitChangeUntracked
	GitChangeDeleted
	GitChangeRenamed
	GitChangeConflicted
)

// GitChange is one changed path, relative to the project root and `/`-separated.
type GitChange struct {
	Path string
	Kind GitChangeKind
	// Staged means the index holds a change for this path (it will be part of the next commit).
	Staged bool
	// Unstaged means the working tree differs from the index (including untracked files).
	Unstaged bool
}

// WorkspaceRoot is the name and the root directory of a workspace or task worktree. A task that runs on an irelay node has
// no directory on this PC: NodeID names the node that holds it, and Path is empty. Its reads go to the node.
type WorkspaceRoot struct {
	Name string
	Path string
	// NodeID is the irelay node that holds the worktree, or empty when the root is on this PC.
	NodeID string
}
