package outbound

import "context"

// NodeEvent is one hook or notification an irelay node reports for a worktree it holds (S11). Worktree is the folder of
// that worktree relative to the worktrees folder, with forward slashes; Payload is the event as the agent sent it. Seq
// numbers the events of the node, and Missed counts the events the node did not deliver just before this one.
type NodeEvent struct {
	Seq      uint64
	Missed   uint64
	Worktree string
	Payload  []byte
}

// NodeEventStream is the master side of the event stream of one node. Next returns the events in the order the node sent
// them and fails when the stream ends; Close ends it.
type NodeEventStream interface {
	Next() (NodeEvent, error)
	Close() error
}

// NodeEvents opens the event streams of the irelay nodes. The caller reads a stream until it fails and opens it again.
type NodeEvents interface {
	// OpenNodeEvents opens the event stream of the node nodeID. A node that cannot be reached is werrors.ErrNodeNotReady.
	OpenNodeEvents(ctx context.Context, nodeID string) (NodeEventStream, error)
}
