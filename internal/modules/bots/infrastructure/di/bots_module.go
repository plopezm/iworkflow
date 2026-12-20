// Package di composes the bots module with constructor injection.
package di

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
)

// botsFolder is the folder, under the data folder, that holds one memory file per bot.
const botsFolder = "bots"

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
	SaveMemory     *application.SaveMemory
	UpdateMemory   *application.UpdateMemory
	DeleteMemory   *application.DeleteMemory
	ListMemories   *application.ListMemories
	SearchMemory   *application.SearchMemory
	RecordMessage  *application.RecordMessage
	SearchSessions *application.SearchSessions
}

type uuidGenerator struct{}

func (uuidGenerator) NewID() string { return uuid.NewString() }

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// errEmbeddingsNotWired is returned until the embeddings client exists. A bot with an embeddings model keeps its
// memories lexical-only meanwhile, and the search says so.
var errEmbeddingsNotWired = errors.New("the embeddings client is not wired yet")

type unwiredEmbedders struct{}

func (unwiredEmbedders) For(context.Context, models.ModelRef) (outbound.Embedder, error) {
	return nil, errEmbeddingsNotWired
}

// NewModule builds the repository on the main database, the per-bot memory files under <dataDir>/bots and the use
// cases. dataDir must be an absolute path (the IWF_HOME data folder).
func NewModule(db *sql.DB, dataDir string) (*Module, error) {
	stores, err := persistence.NewMemoryStores(filepath.Join(dataDir, botsFolder))
	if err != nil {
		return nil, fmt.Errorf("bot memory stores: %w", err)
	}
	repository := persistence.NewRepository(db)
	ids := uuidGenerator{}
	memory := application.MemoryDeps{
		Bots: repository, Stores: stores, Embedders: unwiredEmbedders{}, Clock: systemClock{}, IDs: ids,
		Chunking: models.DefaultChunkOptions(),
	}
	return &Module{
		ListBots:       application.NewListBots(repository),
		GetBot:         application.NewGetBot(repository),
		CreateBot:      application.NewCreateBot(repository, repository, ids),
		UpdateBot:      application.NewUpdateBot(repository, repository),
		DeleteBot:      application.NewDeleteBot(repository, stores),
		ListProviders:  application.NewListProviders(repository),
		CreateProvider: application.NewCreateProvider(repository, ids),
		UpdateProvider: application.NewUpdateProvider(repository, repository),
		DeleteProvider: application.NewDeleteProvider(repository),
		SaveMemory:     application.NewSaveMemory(memory),
		UpdateMemory:   application.NewUpdateMemory(memory),
		DeleteMemory:   application.NewDeleteMemory(memory),
		ListMemories:   application.NewListMemories(memory),
		SearchMemory:   application.NewSearchMemory(memory),
		RecordMessage:  application.NewRecordMessage(memory),
		SearchSessions: application.NewSearchSessions(memory),
	}, nil
}
