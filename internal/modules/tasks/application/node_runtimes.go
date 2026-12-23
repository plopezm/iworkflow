package application

import (
	"context"
	"fmt"

	werrors "iworkflow/internal/modules/tasks/domain/errors"
	"iworkflow/internal/modules/tasks/domain/models"
	"iworkflow/internal/modules/tasks/domain/ports/outbound"
)

// NodeRuntimes tells the task form which agent runtimes a chosen irelay node can run. It applies the rule a start applies
// (nodeProgramRefusal), so the form never offers an agent that its start would refuse.
type NodeRuntimes struct {
	agents   outbound.NodeAgents
	programs outbound.NodePrograms
}

// NewNodeRuntimes returns the filter over the node agents and the node programs of the composition.
func NewNodeRuntimes(agents outbound.NodeAgents, programs outbound.NodePrograms) *NodeRuntimes {
	return &NodeRuntimes{agents: agents, programs: programs}
}

// Filter returns the runtimes of the list that the node nodeID can run, in their order. A name that is not a runtime, and a
// runtime that cannot run on a node at all, are dropped without asking the node. The node is asked once, for the whole list.
// When it cannot be asked, nothing is kept and its error is returned.
func (n *NodeRuntimes) Filter(ctx context.Context, nodeID string, runtimes []string) ([]string, error) {
	kept := make([]string, 0, len(runtimes))
	var programs outbound.NodeProgramSet
	asked := false
	for _, name := range runtimes {
		runtime, err := models.ParseRuntimeID(name)
		if err != nil {
			continue
		}
		program, runs := n.agents.NodeProgram(runtime)
		if !runs {
			continue
		}
		if !asked {
			programs, err = n.programs.Programs(ctx, nodeID)
			if err != nil {
				return nil, fmt.Errorf("ask the node %s for its programs: %w", nodeID, err)
			}
			asked = true
		}
		if nodeProgramRefusal(program, programs) == nil {
			kept = append(kept, name)
		}
	}
	return kept, nil
}

// nodeProgramRefusal is the answer of a node about one of its programs: nil when the node can run it. A node that predates
// the capability route is trusted for Claude Code alone; any other agent is refused there, because its programs are unknown.
// The refusals are returned as they are: their text is the one the user reads.
//
//nolint:wrapcheck // a refusal is returned unwrapped so its text stays the user-visible one (see the comment above)
func nodeProgramRefusal(program string, programs outbound.NodeProgramSet) error {
	if !programs.Known {
		if program == claudeNodeProgram {
			return nil
		}
		return werrors.NodeProgramsUnknown()
	}
	if !programs.Has(program) {
		return werrors.NodeProgramMissing(program)
	}
	return nil
}
