// Package di is the composition root of the cloud accounts feature: it builds the adapters, the use cases and the handlers,
// and exposes the routes, the Settings section and the connections the bots use.
package di

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"

	"iworkflow/internal/modules/cloud_accounts/application"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/inbound"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/facade"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/oauth"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/oauth/bearer"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/persistence"
)

// Deps are the resources the module needs from the composition root.
type Deps struct {
	DB *sql.DB
	// Vault holds the secrets in the database in the application, a fake in the tests.
	Vault outbound.SecretVault
	// OAuth runs the browser sign-ins and the refreshes. Nil builds the client of the real providers, which the module closes
	// in Close; a client given here is the caller's to close.
	OAuth outbound.OAuthClient
	// Bots lists the bots an account can be assigned to.
	Bots outbound.BotCatalog
	// NewID makes account ids. Nil uses application.RandomID.
	NewID application.NewID
	// Now is the clock of the token expiry. Nil uses time.Now.
	Now application.Clock
}

// Module exposes the use cases of the cloud accounts feature, the provider the bots use, the Settings section and the routes.
type Module struct {
	ListAccounts    *application.ListAccounts
	GetAccount      *application.GetAccount
	CreateAccount   *application.CreateAccount
	StartConnect    *application.StartConnect
	SetPassword     *application.SetExchangePassword
	SetClientSecret *application.SetClientSecret
	AssignBots      *application.AssignBots
	DeleteAccount   *application.DeleteAccount
	ListBotAccounts *application.ListBotAccounts
	AccountSecrets  *application.AccountSecrets
	// Provider opens the mail and drive of an account for the bots.
	Provider *facade.Provider

	handlers   *inbound.Handlers
	closeOAuth func() error
}

// NewModule wires the adapters into the use cases, the use cases into the provider and the handlers.
func NewModule(deps Deps) (*Module, error) {
	if deps.DB == nil {
		return nil, errors.New("cloud accounts: the database is required")
	}
	if deps.Vault == nil {
		return nil, errors.New("cloud accounts: the secret vault is required")
	}
	if deps.Bots == nil {
		return nil, errors.New("cloud accounts: the bot catalog is required")
	}
	newID := deps.NewID
	if newID == nil {
		newID = application.RandomID
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}

	flows := newFlows(now)
	base, closeOAuth, err := oauthOf(deps.OAuth)
	if err != nil {
		return nil, err
	}
	oauthClient := watchedOAuth{inner: base, flows: flows}

	store := persistence.NewAccountRepository(deps.DB)
	tokens := application.NewTokenBook(store, deps.Vault, oauthClient, now)
	authorizer := bearer.NewAuthorizer(application.NewAuthorizeAccount(store, tokens), nil)
	credentials := application.NewPasswordCredentials(store, deps.Vault)
	provider := facade.NewProvider(store, authorizer, credentials)

	module := &Module{
		ListAccounts:    application.NewListAccounts(store),
		GetAccount:      application.NewGetAccount(store),
		CreateAccount:   application.NewCreateAccount(store, deps.Vault, newID),
		StartConnect:    application.NewStartConnect(store, deps.Vault, tokens, oauthClient),
		SetPassword:     application.NewSetExchangePassword(store, deps.Vault, tokens),
		SetClientSecret: application.NewSetClientSecret(store, deps.Vault, tokens),
		AssignBots:      application.NewAssignBots(store),
		DeleteAccount:   application.NewDeleteAccount(store, deps.Vault, tokens),
		ListBotAccounts: application.NewListBotAccounts(store),
		AccountSecrets:  application.NewAccountSecrets(deps.Vault, tokens),
		Provider:        provider,
		closeOAuth:      closeOAuth,
	}
	module.handlers = inbound.NewHandlers(inbound.Deps{
		List:     module.ListAccounts,
		Get:      module.GetAccount,
		Create:   module.CreateAccount,
		Connect:  module.StartConnect,
		Password: module.SetPassword,
		Secret:   module.SetClientSecret,
		Assign:   module.AssignBots,
		Remove:   module.DeleteAccount,
		Bots:     deps.Bots,
		Flows:    flows,
		Forget:   provider.Forget,
	})
	return module, nil
}

// oauthOf returns the OAuth client to use and the function that closes it, when the module owns it.
func oauthOf(given outbound.OAuthClient) (outbound.OAuthClient, func() error, error) {
	if given != nil {
		return given, nil, nil
	}
	client := oauth.NewClient(oauth.Options{})
	return client, client.Close, nil
}

// Routes mounts the fragment endpoints of the module. It satisfies web.Module.
func (m *Module) Routes(r chi.Router) {
	m.handlers.Mount(r)
}

// SettingsContent returns the section of the Settings screen. The screen calls it on every render.
func (m *Module) SettingsContent() func(context.Context) templ.Component {
	return m.handlers.SettingsContent()
}

// Close stops the sign-ins in progress and releases the OAuth client the module owns. It is called once, when the application
// stops; a client that was given to the module is not closed here.
func (m *Module) Close() error {
	if m == nil || m.closeOAuth == nil {
		return nil
	}
	if err := m.closeOAuth(); err != nil {
		return fmt.Errorf("close the sign-in client: %w", err)
	}
	return nil
}
