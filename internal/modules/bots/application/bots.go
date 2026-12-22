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

// BotRuns is what DeleteBot needs from the running scheduler: it stops the bot's runs and waits for them, and it wakes
// the clock so the bot's schedules leave it.
type BotRuns interface {
	StopBot(ctx context.Context, botID string) error
	Wake()
}

// DeleteBot removes a bot together with its memory file and its schedules.
//
// The order is fixed: the bot must exist, its runs in progress are stopped and waited for, then its memory file is
// removed, then its row. A failed file removal keeps the bot, which can be deleted again once the cause is gone. A failed
// row removal after the file is gone leaves the bot without its memory, and the error says so; deleting it again
// completes the job. The reverse order would delete the row and then fail to remove the file, orphaning the memory with
// no bot left to reach it. Once the row is gone the runs are stopped again, in case one started meanwhile, and the
// scheduler is woken so the bot's schedules leave its clock. runs may be nil when no scheduler runs.
type DeleteBot struct {
	repo   outbound.BotRepository
	stores outbound.MemoryStores
	runs   BotRuns
}

// NewDeleteBot builds the use case.
func NewDeleteBot(repo outbound.BotRepository, stores outbound.MemoryStores, runs BotRuns) *DeleteBot {
	return &DeleteBot{repo: repo, stores: stores, runs: runs}
}

// Execute fails with ErrBotNotFound, ErrInvalidID (an id that is not a safe file name), ErrMemoryStorage when the
// memory file cannot be removed (the bot is kept) or ErrRepository when the row cannot be removed.
func (u *DeleteBot) Execute(ctx context.Context, id string) error {
	if _, err := u.repo.GetBot(ctx, id); err != nil {
		return fmt.Errorf("delete bot: %w", err)
	}
	if err := u.stopRuns(ctx, id); err != nil {
		return err
	}
	if err := u.stores.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete bot: %w: %w", berrors.ErrMemoryStorage, err)
	}
	if err := u.repo.DeleteBot(ctx, id); err != nil {
		return fmt.Errorf("delete bot: %w", err)
	}
	if err := u.stopRuns(ctx, id); err != nil {
		return err
	}
	if u.runs != nil {
		u.runs.Wake()
	}
	return nil
}

// stopRuns cancels the bot's runs in progress, when a scheduler runs.
func (u *DeleteBot) stopRuns(ctx context.Context, id string) error {
	if u.runs == nil {
		return nil
	}
	if err := u.runs.StopBot(ctx, id); err != nil {
		return fmt.Errorf("delete bot: %w", err)
	}
	return nil
}
