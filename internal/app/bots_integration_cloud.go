package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	botsmodels "iworkflow/internal/modules/bots/domain/models"
	botsoutbound "iworkflow/internal/modules/bots/domain/ports/outbound"
	cloudmodels "iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/infrastructure/adapters/outbound/facade"
)

// cloudAccess is what the bots' cloud integrations need from the cloud_accounts module: the accounts a bot is assigned, the
// connection of one account, and the secret values to hide from every result. The composition root binds it to the module's
// use cases, so this file never imports the cloud feature's application layer.
type cloudAccess struct {
	listForBot func(ctx context.Context, botID string) ([]cloudmodels.Account, error)
	open       func(ctx context.Context, accountID string) (facade.Connection, error)
	secrets    func(ctx context.Context, accountID string) ([]string, error)
}

// cloudBotSource lists the cloud accounts a bot is assigned as its own integrations: one per account, whose id is the alias
// of the account. A bot with no account sees none; an account is never shown to a bot it is not assigned to. An account whose
// integration cannot be built is listed as not configured, with its cause, so the other accounts still work.
type cloudBotSource struct {
	access cloudAccess
	// build makes the integration of one account. Nil builds it with newCloudIntegration.
	build func(account cloudmodels.Account, access cloudAccess) (*cloudIntegration, error)
}

var _ botsoutbound.BotIntegrations = cloudBotSource{}

// IntegrationsOf returns the accounts of the bot as integrations, narrowed to only when it is set.
func (s cloudBotSource) IntegrationsOf(ctx context.Context, botID string, only string) ([]botsoutbound.Integration, error) {
	accounts, err := s.access.listForBot(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("read the cloud accounts of the bot: %w", err)
	}
	build := s.build
	if build == nil {
		build = newCloudIntegration
	}
	out := make([]botsoutbound.Integration, 0, len(accounts))
	for _, account := range accounts {
		if only != "" && account.Alias() != only {
			continue
		}
		integration, err := build(account, s.access)
		if err != nil {
			out = append(out, unavailableCloudAccount{account: account, cause: fmt.Errorf("cloud account %s: %w", account.Alias(), err)})
			continue
		}
		out = append(out, integration)
	}
	return out, nil
}

// unavailableCloudAccount is an account whose integration could not be built. It is listed as not configured with its cause and
// runs nothing, so the other accounts and the other sources of the bot are unaffected.
type unavailableCloudAccount struct {
	account cloudmodels.Account
	cause   error
}

var _ botsoutbound.Integration = unavailableCloudAccount{}

// ID is the alias of the account, the name the model uses.
func (u unavailableCloudAccount) ID() string { return u.account.Alias() }

// Name is the label the user reads.
func (u unavailableCloudAccount) Name() string {
	return cloudKindLabel(u.account.Kind()) + " (" + u.account.Alias() + ")"
}

// Configured reports the failure: the account's integration could not be built, so it is not configured.
func (u unavailableCloudAccount) Configured(context.Context) (bool, error) {
	return false, u.cause
}

// Actions is empty: the account has no action to run.
func (u unavailableCloudAccount) Actions() []botsmodels.IntegrationAction { return nil }

// Secrets is empty: the account holds no credential the tool can see.
func (u unavailableCloudAccount) Secrets(context.Context) ([]string, error) { return nil, nil }

// Resource refuses: the account cannot run anything.
func (u unavailableCloudAccount) Resource(string, json.RawMessage) (string, error) {
	return "", fmt.Errorf("%w: %w", berrors.ErrIntegrationUnavailable, u.cause)
}

// Summary refuses: the account cannot run anything.
func (u unavailableCloudAccount) Summary(string, json.RawMessage) (string, error) {
	return "", fmt.Errorf("%w: %w", berrors.ErrIntegrationUnavailable, u.cause)
}

// Execute refuses: the account cannot run anything.
func (u unavailableCloudAccount) Execute(context.Context, string, json.RawMessage) (string, error) {
	return "", fmt.Errorf("%w: %w", berrors.ErrIntegrationUnavailable, u.cause)
}

// cloudIntegration is one cloud account seen by the bots' integrations tool. It maps each typed action to the mail or the drive
// of the account. It holds no credential: the connection and the secrets come from the cloud module on each call.
type cloudIntegration struct {
	account cloudmodels.Account
	access  cloudAccess
	actions []botsmodels.IntegrationAction
}

var _ botsoutbound.Integration = (*cloudIntegration)(nil)

// newCloudIntegration builds the integration of one account and validates its action definitions.
func newCloudIntegration(account cloudmodels.Account, access cloudAccess) (*cloudIntegration, error) {
	actions, err := cloudActionsOf(account.Kind())
	if err != nil {
		return nil, err
	}
	return &cloudIntegration{account: account, access: access, actions: actions}, nil
}

// ID is the alias of the account: the name the model uses, and part of the approval scope.
func (c *cloudIntegration) ID() string { return c.account.Alias() }

// Name is the label the user reads: the provider family and the alias.
func (c *cloudIntegration) Name() string {
	return cloudKindLabel(c.account.Kind()) + " (" + c.account.Alias() + ")"
}

// Configured reports whether the account is connected. The connection is read from the account store on each listing.
func (c *cloudIntegration) Configured(context.Context) (bool, error) {
	return c.account.Connected(), nil
}

// Actions returns a copy of the typed actions of the account.
func (c *cloudIntegration) Actions() []botsmodels.IntegrationAction {
	return append([]botsmodels.IntegrationAction(nil), c.actions...)
}

// Secrets returns the credential values of the account, so the tool removes them from every result, error and summary.
func (c *cloudIntegration) Secrets(ctx context.Context) ([]string, error) {
	values, err := c.access.secrets(ctx, c.account.ID())
	if err != nil {
		return nil, fmt.Errorf("%s: read the secrets: %w", c.ID(), err)
	}
	return values, nil
}

// Resource names the object a write touches, bounded and hashed so an approval covers only that target. A mail names its
// recipients (not the subject or the body, which the approval's arguments digest covers); a file names its name. The
// account id is part of it, so an approval never carries over to another account with the same alias.
func (c *cloudIntegration) Resource(action string, args json.RawMessage) (string, error) {
	return cloudResourceOf(c.account.ID(), action, args)
}

// Summary is the headline of a write, shown with its arguments: the recipients and the subject of a mail, the name of a file.
func (c *cloudIntegration) Summary(action string, args json.RawMessage) (string, error) {
	return cloudSummaryOf(c.ID(), action, args)
}

// Execute runs one action with the arguments the model sent, after the tool has checked them against the schema. Errors name
// the account and the action; the tool removes the credentials from them.
func (c *cloudIntegration) Execute(ctx context.Context, action string, args json.RawMessage) (string, error) {
	if !c.hasAction(action) {
		return "", fmt.Errorf("%w: %s.%s", berrors.ErrUnknownIntegrationAction, c.ID(), action)
	}
	connection, err := c.access.open(ctx, c.account.ID())
	if err != nil {
		return "", fmt.Errorf("%s: open the account: %w", c.ID(), err)
	}
	output, err := cloudExecute(ctx, connection, action, args)
	if err != nil {
		return "", fmt.Errorf("%s.%s: %w", c.ID(), action, err)
	}
	return output, nil
}

// hasAction says whether the account offers the action: a drive action only for an account with a drive.
func (c *cloudIntegration) hasAction(action string) bool {
	for _, candidate := range c.actions {
		if candidate.Name() == action {
			return true
		}
	}
	return false
}

// cloudKindLabel is the provider family, as the user reads it.
func cloudKindLabel(kind cloudmodels.Kind) string {
	switch kind {
	case cloudmodels.KindGoogle:
		return "Google (Gmail, Drive)"
	case cloudmodels.KindMicrosoft:
		return "Microsoft 365 (Outlook, OneDrive)"
	case cloudmodels.KindExchange:
		return "Exchange (mail)"
	default:
		return "Cloud account"
	}
}

// joinRecipients is the list of recipients as the summary shows it, to, copies and hidden copies in that order.
func joinRecipients(message cloudmodels.OutgoingMail) string {
	all := make([]string, 0, len(message.To())+len(message.Cc())+len(message.Bcc()))
	all = append(all, message.To()...)
	all = append(all, message.Cc()...)
	all = append(all, message.Bcc()...)
	return strings.Join(all, ", ")
}
