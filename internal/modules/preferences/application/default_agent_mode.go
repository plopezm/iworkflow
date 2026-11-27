package application

import (
	"context"

	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/domain/ports/outbound"
)

// GetDefaultAgentMode reads the mode the agents screen starts in.
type GetDefaultAgentMode struct {
	repository outbound.PreferencesRepository
}

// NewGetDefaultAgentMode builds the use case on top of the preferences repository.
func NewGetDefaultAgentMode(repository outbound.PreferencesRepository) *GetDefaultAgentMode {
	return &GetDefaultAgentMode{repository: repository}
}

// Execute returns the chosen mode; chat when nothing was chosen.
func (u *GetDefaultAgentMode) Execute(ctx context.Context) (models.DefaultAgentMode, error) {
	return u.repository.DefaultAgentMode(ctx) //nolint:wrapcheck // storage errors reach the caller unchanged
}

// SaveDefaultAgentMode validates and stores the mode the agents screen starts in.
type SaveDefaultAgentMode struct {
	repository outbound.PreferencesRepository
}

// NewSaveDefaultAgentMode builds the use case on top of the preferences repository.
func NewSaveDefaultAgentMode(repository outbound.PreferencesRepository) *SaveDefaultAgentMode {
	return &SaveDefaultAgentMode{repository: repository}
}

// Execute validates the value and stores it. Invalid input never reaches storage.
func (u *SaveDefaultAgentMode) Execute(ctx context.Context, raw string) (models.DefaultAgentMode, error) {
	mode, err := models.ParseDefaultAgentMode(raw)
	if err != nil {
		return models.DefaultAgentModeChat, err //nolint:wrapcheck // validation errors reach the caller unchanged
	}
	if err := u.repository.SaveDefaultAgentMode(ctx, mode); err != nil {
		return models.DefaultAgentModeChat, err //nolint:wrapcheck // storage errors reach the caller unchanged
	}
	return mode, nil
}
