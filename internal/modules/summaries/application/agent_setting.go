package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

// GetAgentSetting reads the switch that makes the summaries use an agent.
type GetAgentSetting struct {
	settings outbound.SettingStore
}

// NewGetAgentSetting builds the use case on the stored switch.
func NewGetAgentSetting(settings outbound.SettingStore) *GetAgentSetting {
	return &GetAgentSetting{settings: settings}
}

// Execute reports whether the switch is on. It is off by default.
func (u *GetAgentSetting) Execute(ctx context.Context) (bool, error) {
	enabled, err := u.settings.Enabled(ctx)
	if err != nil {
		return false, fmt.Errorf("read the summary setting: %w", err)
	}
	return enabled, nil
}

// SetAgentSetting stores the switch that makes the summaries use an agent.
type SetAgentSetting struct {
	settings outbound.SettingStore
}

// NewSetAgentSetting builds the use case on the stored switch.
func NewSetAgentSetting(settings outbound.SettingStore) *SetAgentSetting {
	return &SetAgentSetting{settings: settings}
}

// Execute stores the switch.
func (u *SetAgentSetting) Execute(ctx context.Context, enabled bool) error {
	if err := u.settings.SetEnabled(ctx, enabled); err != nil {
		return fmt.Errorf("store the summary setting: %w", err)
	}
	return nil
}
