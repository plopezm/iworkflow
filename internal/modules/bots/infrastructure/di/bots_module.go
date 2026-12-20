// Package di composes the bots module with constructor injection.
package di

import (
	"database/sql"

	"github.com/google/uuid"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// Module exposes the use cases of the module. The HTTP handlers are added with the screens.
type Module struct {
	ListBots       *application.ListBots
	GetBot         *application.GetBot
	CreateBot      *application.CreateBot
	UpdateBot      *application.UpdateBot
	DeleteBot      *application.DeleteBot
	ListProviders  *application.ListProviders
	CreateProvider *application.CreateProvider
	UpdateProvider *application.UpdateProvider
	DeleteProvider *application.DeleteProvider
}

type uuidGenerator struct{}

func (uuidGenerator) NewID() string { return uuid.NewString() }

// NewModule builds the repository and the use cases on the main database.
func NewModule(db *sql.DB) *Module {
	repository := persistence.NewRepository(db)
	ids := uuidGenerator{}
	return &Module{
		ListBots:       application.NewListBots(repository),
		GetBot:         application.NewGetBot(repository),
		CreateBot:      application.NewCreateBot(repository, repository, ids),
		UpdateBot:      application.NewUpdateBot(repository, repository),
		DeleteBot:      application.NewDeleteBot(repository),
		ListProviders:  application.NewListProviders(repository),
		CreateProvider: application.NewCreateProvider(repository, ids),
		UpdateProvider: application.NewUpdateProvider(repository, repository),
		DeleteProvider: application.NewDeleteProvider(repository),
	}
}
