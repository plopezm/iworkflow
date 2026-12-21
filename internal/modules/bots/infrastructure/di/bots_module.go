// Package di composes the bots module with constructor injection.
package di

import (
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"iworkflow/internal/modules/bots/application"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/api"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/tools"
)

// botsFolder is the folder, under the data folder, that holds one memory file per bot.
const botsFolder = "bots"

// Explicit timeouts of the outgoing calls to model providers. Reasoning can be slow, so the whole call allows minutes.
const (
	providerCallTimeout   = 3 * time.Minute
	providerHeaderTimeout = 2 * time.Minute
	providerDialTimeout   = 10 * time.Second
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
	SaveMemory     *application.SaveMemory
	UpdateMemory   *application.UpdateMemory
	DeleteMemory   *application.DeleteMemory
	ListMemories   *application.ListMemories
	SearchMemory   *application.SearchMemory
	RecordMessage  *application.RecordMessage
	SearchSessions *application.SearchSessions
	ListSkills     *application.ListSkills
	GetSkill       *application.GetSkill
	CreateSkill    *application.CreateSkill
	UpdateSkill    *application.UpdateSkill
	DeleteSkill    *application.DeleteSkill
	RunBot         *application.RunBot
}

type uuidGenerator struct{}

func (uuidGenerator) NewID() string { return uuid.NewString() }

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// NewProviderClient returns the HTTP client of the model providers: explicit timeouts on the whole call, the response
// headers and the connection. Callers that need another one pass it to NewModule.
//
// The no-redirect guarantee of api.NewTransport holds for the client's redirect policy only. An injected Transport (any
// http.RoundTripper) that follows redirects by itself defeats it. This default Transport is a plain *http.Transport,
// which never follows a redirect, so the guarantee holds for it.
func NewProviderClient() *http.Client {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: providerDialTimeout}).DialContext,
		TLSHandshakeTimeout:   providerDialTimeout,
		ResponseHeaderTimeout: providerHeaderTimeout,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{Timeout: providerCallTimeout, Transport: transport}
}

// NewModule builds the repository on the main database, the per-bot memory files under <dataDir>/bots, the adapters
// of the model providers and the use cases. dataDir must be an absolute path (the IWF_HOME data folder). A nil client
// gets NewProviderClient. A client with its own Transport must not follow redirects by itself (see NewProviderClient).
// The options configure web search and the web_fetch exceptions; without them the web tools run with no search and no
// exception (see ModuleOption).
func NewModule(db *sql.DB, dataDir string, client *http.Client, opts ...ModuleOption) (*Module, error) {
	stores, err := persistence.NewMemoryStores(filepath.Join(dataDir, botsFolder))
	if err != nil {
		return nil, fmt.Errorf("bot memory stores: %w", err)
	}
	if client == nil {
		client = NewProviderClient()
	}
	repository := persistence.NewRepository(db)
	transport := api.NewTransport(client, nil)
	settings := newModuleSettings(opts)
	chat := api.NewChatModels(repository, transport, api.WithClaudeCode(settings.claude))
	embedders := api.NewEmbedders(repository, transport)
	ids := uuidGenerator{}
	memory := application.MemoryDeps{
		Bots: repository, Stores: stores, Embedders: embedders, Clock: systemClock{}, IDs: ids,
		Chunking: models.DefaultChunkOptions(),
	}
	roots := tools.NewBotRoots(repository)
	guardian, auditor, err := newInMemoryGuard(roots)
	if err != nil {
		return nil, fmt.Errorf("bot guard: %w", err)
	}
	executor, err := newCommandExecutor(guardian, auditor)
	if err != nil {
		return nil, fmt.Errorf("bot executor: %w", err)
	}
	fileAndShellTools, err := tools.NewBotTools(guardian, executor, roots)
	if err != nil {
		return nil, fmt.Errorf("bot file and shell tools: %w", err)
	}
	search, err := tools.NewSearchProvider(settings.search)
	if err != nil {
		return nil, fmt.Errorf("bot web search: %w", err)
	}
	web := tools.NewWebTools(tools.WebConfig{Exceptions: settings.fetchExceptions, Search: search})
	skills := application.SkillDeps{Memory: memory, Paths: tools.ScriptPolicy{}}
	scriptRunner, err := tools.NewScriptRunner(executor)
	if err != nil {
		return nil, fmt.Errorf("bot script runner: %w", err)
	}
	skillTools, err := tools.NewSkillTools(tools.SkillToolDeps{
		List: application.NewListSkills(skills), Get: application.NewGetSkill(skills), Roots: roots,
		Runner: scriptRunner,
	})
	if err != nil {
		return nil, fmt.Errorf("bot skill tools: %w", err)
	}
	registry := application.NewToolRegistry(application.NewMemoryTools(memory), application.NewSessionTools(memory), fileAndShellTools, web, skillTools)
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
		ListSkills:     application.NewListSkills(skills),
		GetSkill:       application.NewGetSkill(skills),
		CreateSkill:    application.NewCreateSkill(skills),
		UpdateSkill:    application.NewUpdateSkill(skills),
		DeleteSkill:    application.NewDeleteSkill(skills),
		RunBot: application.NewRunBot(application.RunDeps{
			Bots: repository, Chat: chat, Tools: registry, Memory: memory,
		}),
	}, nil
}
