package application

import (
	"context"

	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/domain/ports/outbound"
)

// GetListenAddress reads the address the user chose for the server; every interface until a choice is made.
type GetListenAddress struct {
	repository outbound.PreferencesRepository
}

// NewGetListenAddress builds the use case on top of the preferences repository.
func NewGetListenAddress(repository outbound.PreferencesRepository) *GetListenAddress {
	return &GetListenAddress{repository: repository}
}

// Execute returns the chosen address.
func (u *GetListenAddress) Execute(ctx context.Context) (models.ListenAddress, error) {
	return u.repository.ListenAddress(ctx) //nolint:wrapcheck // storage errors reach the caller unchanged
}
