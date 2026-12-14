package application

import (
	"context"
	"slices"

	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// ChooseAgent stores the agent the user picked from the installed list in the first-run prompt. It is the first answer
// only: an agent that is stored already is kept, and the result says whether this answer was the one stored.
type ChooseAgent struct {
	choice    outbound.AgentRuntimeChoicePort
	installed *ListRuntimes
}

// NewChooseAgent builds the use case over the choice port and the scan of the installed agents.
func NewChooseAgent(choice outbound.AgentRuntimeChoicePort, installed *ListRuntimes) *ChooseAgent {
	return &ChooseAgent{choice: choice, installed: installed}
}

// Execute validates raw, checks that the agent is installed and stores it when no agent is stored yet. It reports
// whether it stored the agent. An invalid or uninstalled agent stores nothing.
func (u *ChooseAgent) Execute(ctx context.Context, raw string) (bool, error) {
	runtime, err := models.ParseAgentRuntime(raw)
	if err != nil {
		return false, err //nolint:wrapcheck // domain constructor returns a domain error
	}
	if !slices.Contains(u.installed.Execute(ctx), runtime) {
		return false, agenterrors.RuntimeNotInstalled(raw) //nolint:wrapcheck // domain constructor returns a domain error
	}
	stored, err := u.choice.ChooseRuntimeIfUnset(ctx, runtime)
	if err != nil {
		return false, err //nolint:wrapcheck // port errors are domain errors; passed unchanged
	}
	return stored, nil
}
