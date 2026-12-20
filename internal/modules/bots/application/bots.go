package application

import (
	"context"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// BotInput is the editable data of a bot.
type BotInput = models.BotSpec

// checkProviders verifies that the models of the bot point to existing providers and that the embeddings
// provider speaks a protocol with embeddings.
func checkProviders(ctx context.Context, providers outbound.ProviderRepository, bot models.Bot) error {
	if _, err := providers.GetProvider(ctx, bot.Chat().ProviderID); err != nil {
		return fmt.Errorf("chat provider: %w", err)
	}
	if bot.Embedding().IsZero() {
		return nil
	}
	embedder, err := providers.GetProvider(ctx, bot.Embedding().ProviderID)
	if err != nil {
		return fmt.Errorf("embeddings provider: %w", err)
	}
	if !embedder.SupportsEmbeddings() {
		return fmt.Errorf("%w: provider %q has no embeddings endpoint", berrors.ErrInvalidBot, embedder.Name())
	}
	return nil
}

// ListBots returns every bot.
type ListBots struct{ repo outbound.BotRepository }

// NewListBots builds the use case.
func NewListBots(repo outbound.BotRepository) *ListBots { return &ListBots{repo: repo} }

// Execute returns the bots ordered by name.
func (u *ListBots) Execute(ctx context.Context) ([]models.Bot, error) {
	bots, err := u.repo.ListBots(ctx)
	if err != nil {
		return nil, fmt.Errorf("list bots: %w", err)
	}
	return bots, nil
}

// GetBot reads one bot.
type GetBot struct{ repo outbound.BotRepository }

// NewGetBot builds the use case.
func NewGetBot(repo outbound.BotRepository) *GetBot { return &GetBot{repo: repo} }

// Execute fails with ErrBotNotFound.
func (u *GetBot) Execute(ctx context.Context, id string) (models.Bot, error) {
	bot, err := u.repo.GetBot(ctx, id)
	if err != nil {
		return models.Bot{}, fmt.Errorf("get bot: %w", err)
	}
	return bot, nil
}

// CreateBot adds a bot.
type CreateBot struct {
	bots      outbound.BotRepository
	providers outbound.ProviderRepository
	ids       outbound.IDGenerator
}

// NewCreateBot builds the use case.
func NewCreateBot(bots outbound.BotRepository, providers outbound.ProviderRepository, ids outbound.IDGenerator) *CreateBot {
	return &CreateBot{bots: bots, providers: providers, ids: ids}
}

// Execute fails with ErrInvalidBot or ErrProviderNotFound.
func (u *CreateBot) Execute(ctx context.Context, input BotInput) (models.Bot, error) {
	bot, err := models.NewBot(u.ids.NewID(), input)
	if err != nil {
		return models.Bot{}, fmt.Errorf("create bot: %w", err)
	}
	if err := checkProviders(ctx, u.providers, bot); err != nil {
		return models.Bot{}, fmt.Errorf("create bot: %w", err)
	}
	if err := u.bots.SaveBot(ctx, bot); err != nil {
		return models.Bot{}, fmt.Errorf("create bot: %w", err)
	}
	return bot, nil
}

// UpdateBot edits a bot.
type UpdateBot struct {
	bots      outbound.BotRepository
	providers outbound.ProviderRepository
}

// NewUpdateBot builds the use case.
func NewUpdateBot(bots outbound.BotRepository, providers outbound.ProviderRepository) *UpdateBot {
	return &UpdateBot{bots: bots, providers: providers}
}

// Execute fails with ErrBotNotFound, ErrInvalidBot or ErrProviderNotFound.
func (u *UpdateBot) Execute(ctx context.Context, id string, input BotInput) (models.Bot, error) {
	bot, err := models.NewBot(id, input)
	if err != nil {
		return models.Bot{}, fmt.Errorf("update bot: %w", err)
	}
	if err := checkProviders(ctx, u.providers, bot); err != nil {
		return models.Bot{}, fmt.Errorf("update bot: %w", err)
	}
	if err := u.bots.UpdateBot(ctx, bot); err != nil {
		return models.Bot{}, fmt.Errorf("update bot: %w", err)
	}
	return bot, nil
}

// DeleteBot removes a bot.
type DeleteBot struct{ repo outbound.BotRepository }

// NewDeleteBot builds the use case.
func NewDeleteBot(repo outbound.BotRepository) *DeleteBot { return &DeleteBot{repo: repo} }

// Execute fails with ErrBotNotFound.
func (u *DeleteBot) Execute(ctx context.Context, id string) error {
	if err := u.repo.DeleteBot(ctx, id); err != nil {
		return fmt.Errorf("delete bot: %w", err)
	}
	return nil
}
