package outbound

import "context"

// NodePrograms tells which agent programs an irelay node can run. The master asks the node before a start, and the answer
// may be reused for a short time by the adapter.
type NodePrograms interface {
	// Programs reports the agent programs of the node nodeID. A node that predates the capability route answers Known false:
	// its programs are unknown, not missing. A node that cannot be reached is werrors.ErrNodeNotReady.
	Programs(ctx context.Context, nodeID string) (NodeProgramSet, error)
}

// NodeProgramSet is what a node answered about its agent programs.
type NodeProgramSet struct {
	// Known is false when the node has no capability route, so Available says nothing.
	Known bool
	// Available names the programs the node can run.
	Available []string
}

// Has reports whether the node can run the program.
func (s NodeProgramSet) Has(program string) bool {
	for _, name := range s.Available {
		if name == program {
			return true
		}
	}
	return false
}
