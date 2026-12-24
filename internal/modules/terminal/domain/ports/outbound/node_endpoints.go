package outbound

import "context"

// NodeEndpoint is what this PC needs to dial an irelay node: its address and the certificate fingerprint pinned when the
// node was added. A disabled node is found with Enabled false and is refused by the adapters that dial it.
type NodeEndpoint struct {
	ID          string
	Name        string
	Address     string
	Fingerprint string
	Enabled     bool
}

// NodeEndpoints looks up the nodes this PC dials. The terminal module never imports the module that registers the nodes:
// the composition root bridges the two. A node that does not exist is reported as not found, not as an error.
type NodeEndpoints interface {
	Lookup(ctx context.Context, id string) (NodeEndpoint, bool, error)
}
