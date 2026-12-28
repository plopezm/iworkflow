package application

import (
	"context"
	"fmt"

	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// AssignBots replaces the bots that may use an account. An empty list makes the account invisible to every bot.
type AssignBots struct {
	store outbound.AccountStore
}

// NewAssignBots builds the use case.
func NewAssignBots(store outbound.AccountStore) *AssignBots {
	return &AssignBots{store: store}
}

// Execute validates the list (no duplicates, no blank ids), stores it and returns the updated account.
func (a *AssignBots) Execute(ctx context.Context, accountID string, botIDs []string) (models.Account, error) {
	account, err := a.store.Get(ctx, accountID)
	if err != nil {
		return models.Account{}, fmt.Errorf("read account: %w", err)
	}
	assigned, err := account.WithBots(botIDs)
	if err != nil {
		return models.Account{}, fmt.Errorf("validate bots: %w", err)
	}
	if err := a.store.SetBots(ctx, accountID, assigned.BotIDs()); err != nil {
		return models.Account{}, fmt.Errorf("store bots: %w", err)
	}
	return assigned, nil
}
