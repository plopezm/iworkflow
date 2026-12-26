package application

import (
	"context"
	"fmt"
	"strings"

	cerrors "iworkflow/internal/modules/cloud_accounts/domain/errors"
	"iworkflow/internal/modules/cloud_accounts/domain/models"
	"iworkflow/internal/modules/cloud_accounts/domain/ports/outbound"
)

// ListAccounts returns every account, for Settings.
type ListAccounts struct {
	store outbound.AccountStore
}

// NewListAccounts builds the use case.
func NewListAccounts(store outbound.AccountStore) *ListAccounts {
	return &ListAccounts{store: store}
}

// Execute returns the accounts ordered by alias.
func (l *ListAccounts) Execute(ctx context.Context) ([]models.Account, error) {
	accounts, err := l.store.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	return accounts, nil
}

// ListBotAccounts returns the accounts assigned to one bot. A bot with none sees no accounts.
type ListBotAccounts struct {
	store outbound.AccountStore
}

// NewListBotAccounts builds the use case.
func NewListBotAccounts(store outbound.AccountStore) *ListBotAccounts {
	return &ListBotAccounts{store: store}
}

// Execute returns the accounts a bot may use, ordered by alias.
func (l *ListBotAccounts) Execute(ctx context.Context, botID string) ([]models.Account, error) {
	if strings.TrimSpace(botID) == "" {
		return nil, fmt.Errorf("%w: the bot id is required", cerrors.ErrInvalidAccount)
	}
	accounts, err := l.store.ListForBot(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("list bot accounts: %w", err)
	}
	return accounts, nil
}
