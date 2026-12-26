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

// BotFolders judges the directory of a bot before the bot is saved. The composition root supplies it, because only it reads the
// real path of a directory and the data folder. Check returns an error wrapping ErrInvalidBot when the directory is refused.
type BotFolders interface {
	Check(ctx context.Context, workdir string) error
}

// CreateBot adds a bot.
type CreateBot struct {
	bots      outbound.BotRepository
	providers outbound.ProviderRepository
	ids       outbound.IDGenerator
	folders   BotFolders
}

// NewCreateBot builds the use case. folders judges the bot's directory before the bot is saved.
func NewCreateBot(bots outbound.BotRepository, providers outbound.ProviderRepository, ids outbound.IDGenerator, folders BotFolders) *CreateBot {
	return &CreateBot{bots: bots, providers: providers, ids: ids, folders: folders}
}

// Execute fails with ErrInvalidBot (an invalid field, or a directory that is or contains the data folder) or ErrProviderNotFound.
func (u *CreateBot) Execute(ctx context.Context, input BotInput) (models.Bot, error) {
	bot, err := models.NewBot(u.ids.NewID(), input)
	if err != nil {
		return models.Bot{}, fmt.Errorf("create bot: %w", err)
	}
	if err := checkProviders(ctx, u.providers, bot); err != nil {
		return models.Bot{}, fmt.Errorf("create bot: %w", err)
	}
	if err := u.folders.Check(ctx, bot.Workdir()); err != nil {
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
	folders   BotFolders
}

// NewUpdateBot builds the use case. folders judges the bot's directory before the bot is saved.
func NewUpdateBot(bots outbound.BotRepository, providers outbound.ProviderRepository, folders BotFolders) *UpdateBot {
	return &UpdateBot{bots: bots, providers: providers, folders: folders}
}

// Execute fails with ErrBotNotFound, ErrInvalidBot (an invalid field, or a directory that is or contains the data folder) or
// ErrProviderNotFound. The directory is judged only when the bot sets it to a different one (see checkDirectory).
func (u *UpdateBot) Execute(ctx context.Context, id string, input BotInput) (models.Bot, error) {
	bot, err := models.NewBot(id, input)
	if err != nil {
		return models.Bot{}, fmt.Errorf("update bot: %w", err)
	}
	if err := checkProviders(ctx, u.providers, bot); err != nil {
		return models.Bot{}, fmt.Errorf("update bot: %w", err)
	}
	if err := u.checkDirectory(ctx, id, bot.Workdir()); err != nil {
		return models.Bot{}, fmt.Errorf("update bot: %w", err)
	}
	if err := u.bots.UpdateBot(ctx, bot); err != nil {
		return models.Bot{}, fmt.Errorf("update bot: %w", err)
	}
	return bot, nil
}

// checkDirectory judges the directory of the bot only when it is set to a different one. A bot saved before the folder rule keeps
// its directory, so it can still be paused or edited; setting that directory anew is judged like any other.
func (u *UpdateBot) checkDirectory(ctx context.Context, id string, workdir string) error {
	stored, err := u.bots.GetBot(ctx, id)
	if err != nil {
		return fmt.Errorf("read the bot: %w", err)
	}
	if stored.Workdir() == workdir {
		return nil
	}
	if err := u.folders.Check(ctx, workdir); err != nil {
		return fmt.Errorf("check the bot's directory: %w", err)
	}
	return nil
}

// BotRuns is what DeleteBot needs from the running scheduler: it stops the bot's runs and waits for them, and it wakes
// the clock so the bot's schedules leave it.
type BotRuns interface {
	StopBot(ctx context.Context, botID string) error
	Wake()
}

// BotChats is what DeleteBot needs from the chat: it closes the bot's chat and waits for its answers, and it reopens the chat
// when the deletion fails. The chat turns satisfy it.
type BotChats interface {
	StopBot(ctx context.Context, botID string) error
	ReopenBot(botID string)
}

// DeleteBot removes a bot together with its memory file and its schedules.
//
// The order is fixed: the bot must exist, its runs in progress are stopped and waited for, its chat is closed and its answers
// are stopped and waited for, then its memory file is removed, then its row. A failed file removal keeps the bot, which can be
// deleted again once the cause is gone, and its chat is reopened. A failed row removal after the file is gone leaves the bot
// without its memory, and the error says so; deleting it again completes the job. The reverse order would delete the row and
// then fail to remove the file, orphaning the memory with no bot left to reach it. The chat stays closed once the row is gone,
// so no answer can write the file back. The runs are stopped again, in case one started meanwhile, and the scheduler is woken
// so the bot's schedules leave its clock. runs and chats may be nil when no scheduler or chat runs.
type DeleteBot struct {
	repo   outbound.BotRepository
	stores outbound.MemoryStores
	runs   BotRuns
	chats  BotChats
}

// NewDeleteBot builds the use case. chats may be nil when no chat runs.
func NewDeleteBot(repo outbound.BotRepository, stores outbound.MemoryStores, runs BotRuns, chats BotChats) *DeleteBot {
	return &DeleteBot{repo: repo, stores: stores, runs: runs, chats: chats}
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
	if err := u.closeChat(ctx, id); err != nil {
		return err
	}
	if err := u.stores.Delete(ctx, id); err != nil {
		u.reopenChat(id)
		return fmt.Errorf("delete bot: %w: %w", berrors.ErrMemoryStorage, err)
	}
	if err := u.repo.DeleteBot(ctx, id); err != nil {
		u.reopenChat(id)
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

// closeChat closes the bot's chat and waits for its answers, when a chat runs. A failure reopens the chat: the bot is kept.
func (u *DeleteBot) closeChat(ctx context.Context, id string) error {
	if u.chats == nil {
		return nil
	}
	if err := u.chats.StopBot(ctx, id); err != nil {
		u.chats.ReopenBot(id)
		return fmt.Errorf("delete bot: %w", err)
	}
	return nil
}

// reopenChat lets the bot's chat accept sends again, when the deletion fails after the chat was closed.
func (u *DeleteBot) reopenChat(id string) {
	if u.chats != nil {
		u.chats.ReopenBot(id)
	}
}
