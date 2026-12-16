package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/summaries/domain/models"
	"iworkflow/internal/modules/summaries/domain/ports/outbound"
)

// GetPromptInstruction gives the text appended to the prompts the user sends to a task agent. It is the summary block
// instruction while the switch is on, and nothing otherwise.
type GetPromptInstruction struct {
	settings outbound.SettingStore
}

// NewGetPromptInstruction builds the use case on the stored switch.
func NewGetPromptInstruction(settings outbound.SettingStore) *GetPromptInstruction {
	return &GetPromptInstruction{settings: settings}
}

// Execute returns the instruction when the switch is on. A switch that cannot be read counts as off: no instruction
// is sent, so the agent is not asked for a block nobody will read.
func (u *GetPromptInstruction) Execute(ctx context.Context) string {
	enabled, err := u.settings.Enabled(ctx)
	if err != nil || !enabled {
		return ""
	}
	return models.PromptInstruction
}

// GetCaptureSetting reads the switch that asks the agent for a summary block.
type GetCaptureSetting struct {
	settings outbound.SettingStore
}

// NewGetCaptureSetting builds the use case on the stored switch.
func NewGetCaptureSetting(settings outbound.SettingStore) *GetCaptureSetting {
	return &GetCaptureSetting{settings: settings}
}

// Execute reports whether the switch is on.
func (u *GetCaptureSetting) Execute(ctx context.Context) (bool, error) {
	enabled, err := u.settings.Enabled(ctx)
	if err != nil {
		return false, fmt.Errorf("read the summary setting: %w", err)
	}
	return enabled, nil
}

// SetCaptureSetting stores the switch that asks the agent for a summary block.
type SetCaptureSetting struct {
	settings outbound.SettingStore
}

// NewSetCaptureSetting builds the use case on the stored switch.
func NewSetCaptureSetting(settings outbound.SettingStore) *SetCaptureSetting {
	return &SetCaptureSetting{settings: settings}
}

// Execute stores the switch.
func (u *SetCaptureSetting) Execute(ctx context.Context, enabled bool) error {
	if err := u.settings.SetEnabled(ctx, enabled); err != nil {
		return fmt.Errorf("store the summary setting: %w", err)
	}
	return nil
}
