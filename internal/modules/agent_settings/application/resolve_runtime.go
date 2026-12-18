package application

import (
	"context"

	agenterrors "iworkflow/internal/modules/agent_settings/domain/errors"
	"iworkflow/internal/modules/agent_settings/domain/models"
)

// ResolveRuntime turns the agent a launch asks for into one that runs on this machine. There is no default agent: a
// launch that asks for none fails with NoAgentChosen. The requested agent is used when installed or when its probe could not finish. Otherwise the first installed agent, in selector
// order, takes its place without asking: an agent that was uninstalled after being chosen must not block the work.
type ResolveRuntime struct {
	installed *ListRuntimes
}

// NewResolveRuntime builds the use case over the installed agents list.
func NewResolveRuntime(installed *ListRuntimes) *ResolveRuntime {
	return &ResolveRuntime{installed: installed}
}

// Execute returns the runtime to launch. It fails with NoAgentChosen when none is requested and with
// NoRuntimeInstalled when no supported agent is installed.
func (u *ResolveRuntime) Execute(ctx context.Context, requested *models.AgentRuntime) (models.AgentRuntime, error) {
	if requested == nil {
		return "", agenterrors.NoAgentChosen() //nolint:wrapcheck // domain constructor returns a domain error
	}
	wanted := *requested
	installed := u.installed.Execute(ctx)
	for _, runtime := range installed {
		if runtime == wanted {
			return wanted, nil
		}
	}
	// A probe that could not finish (a slow login shell on Windows) proves nothing about the agent the user already
	// configured: launch it instead of failing or swapping it for another one.
	if u.installed.Undetermined(ctx, wanted) {
		return wanted, nil
	}
	if len(installed) == 0 {
		return "", agenterrors.NoRuntimeInstalled() //nolint:wrapcheck // domain constructor returns a domain error
	}
	return installed[0], nil
}
