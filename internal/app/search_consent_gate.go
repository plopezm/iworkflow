package app

import (
	"context"
	"fmt"

	botsinbound "iworkflow/internal/modules/bots/infrastructure/adapters/inbound"
)

// modeChooser reads whether the default agent mode is chosen. The preferences use case implements it.
type modeChooser interface {
	Execute(ctx context.Context) (bool, error)
}

// searchConsentGate answers the bots whether the questions asked before the managed search dialog are settled: the agent
// question is settled, and the default agent mode is chosen. The dialog waits for both, so the prompts come in the order
// language, agent, mode and then search. The language is checked by the bots handler itself.
type searchConsentGate struct {
	mode  modeChooser
	agent *agentChoiceGate
}

var _ botsinbound.FirstRunGate = (*searchConsentGate)(nil)

// EarlierQuestionsSettled reports whether the agent question is settled and the mode is chosen. A failed read is returned with
// false, so the dialog keeps waiting rather than asking too early.
func (g *searchConsentGate) EarlierQuestionsSettled(ctx context.Context) (bool, error) {
	settled, err := g.agent.AgentQuestionSettled(ctx)
	if err != nil {
		return false, fmt.Errorf("read the agent question: %w", err)
	}
	if !settled {
		return false, nil
	}
	chosen, err := g.mode.Execute(ctx)
	if err != nil {
		return false, fmt.Errorf("read the default agent mode: %w", err)
	}
	return chosen, nil
}
