package app

import (
	"context"
	"errors"
	"fmt"

	"iworkflow/internal/core/i18n"
	botsmodels "iworkflow/internal/modules/bots/domain/models"
	cloudoutbound "iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
	cloudaccountsdi "iworkflow/internal/modules/cloud_accounts/infrastructure/di"
)

// msgSettingsCloud is the label of the cloud accounts section of the Integrations group of the Settings screen.
var msgSettingsCloud = i18n.Msg{En: "Cloud accounts", Es: "Cuentas en la nube", Zh: "云账户", De: "Cloud-Konten", Fr: "Comptes cloud"}

// cloudBotCatalog lists the bots for the cloud accounts screen. The cloud module is built before the bots module, which needs
// the cloud accounts as its integrations, so the list is bound once the bots exist.
type cloudBotCatalog struct {
	list func(ctx context.Context) ([]botsmodels.Bot, error)
}

var _ cloudoutbound.BotCatalog = (*cloudBotCatalog)(nil)

// ListBots returns the bots in the order the bots module lists them, as the cloud accounts feature names them.
func (c *cloudBotCatalog) ListBots(ctx context.Context) ([]cloudoutbound.BotRef, error) {
	if c.list == nil {
		return nil, errors.New("the bots are not composed yet")
	}
	bots, err := c.list(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the bots: %w", err)
	}
	refs := make([]cloudoutbound.BotRef, 0, len(bots))
	for _, bot := range bots {
		refs = append(refs, cloudoutbound.BotRef{ID: bot.ID(), Name: bot.Name()})
	}
	return refs, nil
}

// cloudBotSourceOf is the source of the cloud accounts the bots see as their own integrations: the accounts assigned to the bot,
// their connection, their drive or mail, and their secret values for the redaction. It binds the cloud module's use cases only.
func cloudBotSourceOf(module *cloudaccountsdi.Module) cloudBotSource {
	return cloudBotSource{access: cloudAccess{
		listForBot: module.ListBotAccounts.Execute,
		open:       module.Provider.Open,
		secrets:    module.AccountSecrets.Execute,
	}}
}
