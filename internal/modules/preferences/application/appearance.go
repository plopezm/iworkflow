package application

import (
	"context"

	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/domain/ports/outbound"
)

// GetAppearance reads the look of the interface; the defaults until one is saved.
type GetAppearance struct {
	repository outbound.PreferencesRepository
}

// NewGetAppearance builds the use case on top of the preferences repository.
func NewGetAppearance(repository outbound.PreferencesRepository) *GetAppearance {
	return &GetAppearance{repository: repository}
}

// Execute returns the saved look, or the defaults when nothing valid is saved.
func (u *GetAppearance) Execute(ctx context.Context) (models.Appearance, error) {
	look, err := u.repository.Appearance(ctx)
	if err != nil {
		return models.DefaultAppearance(), err //nolint:wrapcheck // storage errors reach the caller unchanged
	}
	if look == nil {
		return models.DefaultAppearance(), nil
	}
	return *look, nil
}

// SaveAppearance validates the whole look and stores it. Invalid input never reaches storage.
type SaveAppearance struct {
	repository outbound.PreferencesRepository
}

// NewSaveAppearance builds the use case on top of the preferences repository.
func NewSaveAppearance(repository outbound.PreferencesRepository) *SaveAppearance {
	return &SaveAppearance{repository: repository}
}

// Execute validates the input and stores the resulting look, which is returned.
func (u *SaveAppearance) Execute(ctx context.Context, input models.AppearanceInput) (models.Appearance, error) {
	look, err := models.NewAppearance(input)
	if err != nil {
		return models.Appearance{}, err //nolint:wrapcheck // validation errors reach the caller unchanged
	}
	if err := u.repository.SaveAppearance(ctx, look); err != nil {
		return models.Appearance{}, err //nolint:wrapcheck // storage errors reach the caller unchanged
	}
	return look, nil
}

// ResetAppearance stores the defaults and returns them.
type ResetAppearance struct {
	repository outbound.PreferencesRepository
}

// NewResetAppearance builds the use case on top of the preferences repository.
func NewResetAppearance(repository outbound.PreferencesRepository) *ResetAppearance {
	return &ResetAppearance{repository: repository}
}

// Execute replaces the saved look with the defaults.
func (u *ResetAppearance) Execute(ctx context.Context) (models.Appearance, error) {
	look := models.DefaultAppearance()
	if err := u.repository.SaveAppearance(ctx, look); err != nil {
		return models.Appearance{}, err //nolint:wrapcheck // storage errors reach the caller unchanged
	}
	return look, nil
}
