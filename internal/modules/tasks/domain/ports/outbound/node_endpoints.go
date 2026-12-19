package outbound

import "context"

// NodeEndpoint is what the master needs to dial an irelay node: its address, the certificate fingerprint pinned when the
// node was added, and whether the node may run tasks. A node that is disabled is still returned, so the caller can tell
// it from an unknown one.
type NodeEndpoint struct {
	ID          string
	Name        string
	Address     string
	Fingerprint string
	Enabled     bool
}

// NodeEndpoints looks up the nodes the master dials. The tasks module never imports the module that registers the nodes;
// the composition root implements it over that module.
type NodeEndpoints interface {
	// Lookup returns the node with the identifier. The bool is false when no node has it; a registry failure is the error.
	Lookup(ctx context.Context, id string) (NodeEndpoint, bool, error)
}
