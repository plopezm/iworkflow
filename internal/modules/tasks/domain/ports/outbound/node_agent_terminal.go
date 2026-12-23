package outbound

import (
	"context"

	"iworkflow/internal/modules/tasks/domain/models"
)

// NodeProgram is the agent program a node runs for a task in a terminal session: the program name, resolved by the node
// with its own search, its arguments, and the side channel the node installs for it ("claude", or empty for none). It
// holds no path of this PC and no secret: the node has its own binary, its own hook settings and its own logins (S14).
type NodeProgram struct {
	Name string
	Args []string
	Hook string
}

// NodeAgentTerminal starts the agent of a task that runs on an irelay node, in a terminal session of the node that the
// terminal of the task shows. The composition root implements it over the terminal module, so tasks never imports it.
type NodeAgentTerminal interface {
	// SpawnOnNode starts program in the worktree of the task on its node, registers the session for the task, and returns
	// the id of the session. A node that does not have the program, or cannot be reached, refuses it with its reason.
	SpawnOnNode(ctx context.Context, taskID models.TaskID, program NodeProgram) (string, error)
}
