package application

import (
	"context"

	"iworkflow/internal/modules/agent_settings/domain/ports/outbound"
)

// IsAgentChosen reports whether the user has chosen an agent. A stored runtime counts even when its executable was
// removed since. A failed read is returned with false.
type IsAgentChosen struct {
	repository outbound.AgentSettingsRepositoryPort
}

// NewIsAgentChosen builds the use case over the settings repository.
func NewIsAgentChosen(repository outbound.AgentSettingsRepositoryPort) *IsAgentChosen {
	return &IsAgentChosen{repository: repository}
}

// Execute reports whether a runtime is stored.
func (u *IsAgentChosen) Execute(ctx context.Context) (bool, error) {
	settings, err := u.repository.Get(ctx)
	if err != nil {
		return false, err //nolint:wrapcheck // port errors are domain errors; passed unchanged
	}
	return settings.Runtime != nil, nil
}
