package relayproto

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

// AgentProgramsPath answers which agent programs the node can run. It is a GET under the protocol version rule of every
// route, and it names programs, never paths: the master chooses the program, the node finds it.
const AgentProgramsPath string = BasePath + "/agents"

// KnownAgentPrograms are the agent programs a master asks a node about, by the name a terminal launch names them with. A
// program that is not in this list is not reported; the master only starts the ones it knows.
var KnownAgentPrograms = []string{"claude", "pi", "gentle-shell", "codex"}

// AgentProgram is one known program and whether the node can run it: it resolves on the node's PATH or through an
// operator override (irelay --agent-bin).
type AgentProgram struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
}

// AgentProgramsResult lists every known program, in KnownAgentPrograms order.
type AgentProgramsResult struct {
	Programs []AgentProgram `json:"programs"`
}

// AgentPrograms asks the node which known agent programs it can run.
func AgentPrograms(ctx context.Context, client *http.Client, baseURL string) (AgentProgramsResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+AgentProgramsPath, nil)
	if err != nil {
		return AgentProgramsResult{}, fmt.Errorf("build the request for %s: %w", AgentProgramsPath, err)
	}
	var out AgentProgramsResult
	if err := doLimit(client, req, &out, maxListAnswerBytes); err != nil {
		return AgentProgramsResult{}, err
	}
	return out, nil
}
