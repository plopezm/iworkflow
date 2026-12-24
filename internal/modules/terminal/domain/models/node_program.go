package models

// NodeProgram is a program a task runs in a terminal session on its irelay node. Name is resolved by the node with its own
// search, Args are its arguments, and Hook names the side channel the node installs for it (empty for none). It carries
// no path of this PC and no secret.
type NodeProgram struct {
	Name string
	Args []string
	Hook string
}
