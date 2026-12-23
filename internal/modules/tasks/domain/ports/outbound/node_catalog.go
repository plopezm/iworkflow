package outbound

import "context"

// NodeOption is an irelay node a task can run on: its identifier and the name the user gave it.
type NodeOption struct {
	ID   string
	Name string
}

// NodeCatalog tells which irelay nodes the tasks may run on, so that the tasks module never imports the module that
// registers the nodes. The composition root implements it. A node that does not exist and a node that is disabled are
// both not available.
type NodeCatalog interface {
	// Enabled lists the nodes a task may run on, in the order the registry lists them.
	Enabled(ctx context.Context) ([]NodeOption, error)
	// Get returns the node with the identifier. The bool is true only when the node exists and is enabled.
	Get(ctx context.Context, id string) (NodeOption, bool, error)
}
