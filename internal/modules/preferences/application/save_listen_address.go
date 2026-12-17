package application

import (
	"context"

	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/domain/ports/outbound"
)

// SaveListenAddress validates and stores the address the server binds to (applied on the next start).
type SaveListenAddress struct {
	repository outbound.PreferencesRepository
}

// NewSaveListenAddress builds the use case on top of the preferences repository.
func NewSaveListenAddress(repository outbound.PreferencesRepository) *SaveListenAddress {
	return &SaveListenAddress{repository: repository}
}

// Execute validates the address and stores it. Invalid addresses never reach storage.
func (u *SaveListenAddress) Execute(ctx context.Context, raw string) (models.ListenAddress, error) {
	address, err := models.ParseListenAddress(raw)
	if err != nil {
		return models.ListenAddress{}, err //nolint:wrapcheck // validation errors reach the caller unchanged
	}
	if err := u.repository.SaveListenAddress(ctx, address); err != nil {
		return models.ListenAddress{}, err //nolint:wrapcheck // storage errors reach the caller unchanged
	}
	return address, nil
}
