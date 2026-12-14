package app

import (
	"context"
	"fmt"

	agentsettingsapp "iworkflow/internal/modules/agent_settings/application"
	prefsinbound "iworkflow/internal/modules/preferences/infrastructure/adapters/inbound"
)

// agentChoiceGate answers the preferences module whether the first-run agent question is settled: an agent is chosen,
// or no agent is installed. The mode prompt waits for it, so the two prompts come in the order language, agent, mode.
// The preferences module is built before the agent settings module, so the use cases are bound once that one exists.
type agentChoiceGate struct {
	isChosen     *agentsettingsapp.IsAgentChosen
	listRuntimes *agentsettingsapp.ListRuntimes
}

var _ prefsinbound.AgentChoiceGate = (*agentChoiceGate)(nil)

// bind attaches the agent settings use cases. It runs once, in New, before any request is served.
func (g *agentChoiceGate) bind(isChosen *agentsettingsapp.IsAgentChosen, listRuntimes *agentsettingsapp.ListRuntimes) {
	g.isChosen = isChosen
	g.listRuntimes = listRuntimes
}

// AgentQuestionSettled reports whether the agent is chosen or nothing is installed to choose from. A failed read is
// returned with false, so the mode prompt keeps waiting rather than asking too early.
func (g *agentChoiceGate) AgentQuestionSettled(ctx context.Context) (bool, error) {
	chosen, err := g.isChosen.Execute(ctx)
	if err != nil {
		return false, fmt.Errorf("read the chosen agent: %w", err)
	}
	if chosen {
		return true, nil
	}
	return len(g.listRuntimes.Execute(ctx)) == 0, nil
}
