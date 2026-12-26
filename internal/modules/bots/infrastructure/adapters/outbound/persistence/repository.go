// Package persistence implements the bot and provider repository ports on SQLite through sqlc.
package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"modernc.org/sqlite"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/gen"
)

// Extended result codes SQLite reports for a broken foreign key: a missing parent row, and a RESTRICT action that
// refuses to delete a parent still referenced (raised as a constraint trigger).
const (
	sqliteConstraintForeignKey = 787
	sqliteConstraintPrimaryKey = 1555
	sqliteConstraintTrigger    = 1811
)

// Repository stores bots and providers in the bots and bot_providers tables. It implements both ports.
type Repository struct {
	queries *gen.Queries
}

var (
	_ outbound.BotRepository      = (*Repository)(nil)
	_ outbound.ProviderRepository = (*Repository)(nil)
)

// NewRepository builds the repository on an open database.
func NewRepository(db *sql.DB) *Repository { return &Repository{queries: gen.New(db)} }

// ListProviders returns the providers ordered by name.
func (r *Repository) ListProviders(ctx context.Context) ([]models.Provider, error) {
	rows, err := r.queries.ListProviders(ctx)
	if err != nil {
		return nil, repositoryError(err)
	}
	providers := make([]models.Provider, 0, len(rows))
	for _, row := range rows {
		provider, err := toProvider(row)
		if err != nil {
			return nil, err
		}
		providers = append(providers, provider)
	}
	return providers, nil
}

// GetProvider fails with ErrProviderNotFound.
func (r *Repository) GetProvider(ctx context.Context, id string) (models.Provider, error) {
	row, err := r.queries.GetProvider(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Provider{}, berrors.ErrProviderNotFound
	}
	if err != nil {
		return models.Provider{}, repositoryError(err)
	}
	return toProvider(row)
}

// SaveProvider inserts a new provider.
func (r *Repository) SaveProvider(ctx context.Context, provider models.Provider) error {
	err := r.queries.InsertProvider(ctx, gen.InsertProviderParams{
		ID: provider.ID(), Name: provider.Name(), Kind: string(provider.Kind()), CredentialKind: string(provider.Credential()),
		BaseUrl: provider.BaseURL(), Secret: provider.Secret(),
	})
	if err != nil {
		return repositoryError(err)
	}
	return nil
}

// UpdateProvider replaces every editable field.
func (r *Repository) UpdateProvider(ctx context.Context, provider models.Provider) error {
	changed, err := r.queries.UpdateProvider(ctx, gen.UpdateProviderParams{
		ID: provider.ID(), Name: provider.Name(), Kind: string(provider.Kind()), CredentialKind: string(provider.Credential()),
		BaseUrl: provider.BaseURL(), Secret: provider.Secret(),
	})
	return affected(changed, err, berrors.ErrProviderNotFound)
}

// DeleteProvider removes the provider; a provider a bot still uses fails with ErrProviderInUse.
func (r *Repository) DeleteProvider(ctx context.Context, id string) error {
	changed, err := r.queries.DeleteProvider(ctx, id)
	if isForeignKey(err) {
		return berrors.ErrProviderInUse
	}
	return affected(changed, err, berrors.ErrProviderNotFound)
}

// ListBots returns the bots ordered by name.
func (r *Repository) ListBots(ctx context.Context) ([]models.Bot, error) {
	rows, err := r.queries.ListBots(ctx)
	if err != nil {
		return nil, repositoryError(err)
	}
	bots := make([]models.Bot, 0, len(rows))
	for _, row := range rows {
		bot, err := toBot(gen.Bot(row))
		if err != nil {
			return nil, err
		}
		bots = append(bots, bot)
	}
	return bots, nil
}

// GetBot fails with ErrBotNotFound.
func (r *Repository) GetBot(ctx context.Context, id string) (models.Bot, error) {
	row, err := r.queries.GetBot(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Bot{}, berrors.ErrBotNotFound
	}
	if err != nil {
		return models.Bot{}, repositoryError(err)
	}
	return toBot(gen.Bot(row))
}

// SaveBot inserts a new bot, recording the real path of its directory now; a missing provider fails with ErrProviderNotFound.
func (r *Repository) SaveBot(ctx context.Context, bot models.Bot) error {
	bot, err := recordDirectory(bot)
	if err != nil {
		return err
	}
	toolsets, err := encodeToolsets(bot)
	if err != nil {
		return err
	}
	err = r.queries.InsertBot(ctx, gen.InsertBotParams{
		ID: bot.ID(), Name: bot.Name(), SystemPrompt: bot.SystemPrompt(),
		ChatProviderID: bot.Chat().ProviderID, ChatModel: bot.Chat().Model, Effort: string(bot.Effort()),
		EmbeddingProviderID: optionalText(bot.Embedding().ProviderID), EmbeddingModel: bot.Embedding().Model,
		Workdir: bot.Workdir(), WorkdirReal: bot.RealWorkdir(), Toolsets: toolsets, Paused: boolInt(bot.Paused()),
	})
	if isForeignKey(err) {
		return berrors.ErrProviderNotFound
	}
	if err != nil {
		return repositoryError(err)
	}
	return nil
}

// UpdateBot replaces every editable field and records the real path of the directory it is saved with.
func (r *Repository) UpdateBot(ctx context.Context, bot models.Bot) error {
	bot, err := recordDirectory(bot)
	if err != nil {
		return err
	}
	toolsets, err := encodeToolsets(bot)
	if err != nil {
		return err
	}
	changed, err := r.queries.UpdateBot(ctx, gen.UpdateBotParams{
		ID: bot.ID(), Name: bot.Name(), SystemPrompt: bot.SystemPrompt(),
		ChatProviderID: bot.Chat().ProviderID, ChatModel: bot.Chat().Model, Effort: string(bot.Effort()),
		EmbeddingProviderID: optionalText(bot.Embedding().ProviderID), EmbeddingModel: bot.Embedding().Model,
		Workdir: bot.Workdir(), WorkdirReal: bot.RealWorkdir(), Toolsets: toolsets, Paused: boolInt(bot.Paused()),
	})
	if isForeignKey(err) {
		return berrors.ErrProviderNotFound
	}
	return affected(changed, err, berrors.ErrBotNotFound)
}

// RecordDirectory stores real as the bot's recorded directory when the bot still has the directory workdir and has no record or
// the same one. It reports false when nothing was stored.
func (r *Repository) RecordDirectory(ctx context.Context, id string, workdir string, real string) (bool, error) {
	changed, err := r.queries.RecordBotDirectory(ctx, gen.RecordBotDirectoryParams{RealPath: real, ID: id, Workdir: workdir})
	if err != nil {
		return false, repositoryError(err)
	}
	return changed > 0, nil
}

// DeleteBot removes the bot.
func (r *Repository) DeleteBot(ctx context.Context, id string) error {
	changed, err := r.queries.DeleteBot(ctx, id)
	return affected(changed, err, berrors.ErrBotNotFound)
}

// recordDirectory returns bot with the real path of its directory recorded now (see realDirectory).
func recordDirectory(bot models.Bot) (models.Bot, error) {
	recorded, err := bot.WithRealWorkdir(realDirectory(bot.Workdir()))
	if err != nil {
		return models.Bot{}, fmt.Errorf("record the directory of bot %s: %w", bot.ID(), err)
	}
	return recorded, nil
}

// realDirectory is the path the directory's configured path leads to, with every link resolved. A directory that does not
// resolve (it is missing) is recorded as configured: it grants nothing until it resolves to that same path.
func realDirectory(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

func toProvider(row gen.BotProvider) (models.Provider, error) {
	provider, err := models.RestoreProvider(row.ID, row.Name, models.ProviderKind(row.Kind), models.CredentialKind(row.CredentialKind), row.BaseUrl, row.Secret)
	if err != nil {
		return models.Provider{}, fmt.Errorf("%w: stored provider %s: %w", berrors.ErrRepository, row.ID, err)
	}
	return provider, nil
}

func toBot(row gen.Bot) (models.Bot, error) {
	var toolsets []models.Toolset
	if err := json.Unmarshal([]byte(row.Toolsets), &toolsets); err != nil {
		return models.Bot{}, fmt.Errorf("%w: stored bot %s toolsets: %w", berrors.ErrRepository, row.ID, err)
	}
	bot, err := models.NewBot(row.ID, models.BotSpec{
		Name: row.Name, SystemPrompt: row.SystemPrompt,
		Chat:      models.ModelRef{ProviderID: row.ChatProviderID, Model: row.ChatModel},
		Embedding: models.ModelRef{ProviderID: row.EmbeddingProviderID.String, Model: row.EmbeddingModel},
		Effort:    models.Effort(row.Effort), Workdir: row.Workdir, Toolsets: toolsets, Paused: row.Paused != 0,
	})
	if err != nil {
		return models.Bot{}, fmt.Errorf("%w: stored bot %s: %w", berrors.ErrRepository, row.ID, err)
	}
	bot, err = bot.WithRealWorkdir(row.WorkdirReal)
	if err != nil {
		return models.Bot{}, fmt.Errorf("%w: stored bot %s directory record: %w", berrors.ErrRepository, row.ID, err)
	}
	return bot, nil
}

func encodeToolsets(bot models.Bot) (string, error) {
	encoded, err := json.Marshal(bot.Toolsets())
	if err != nil {
		return "", repositoryError(err)
	}
	return string(encoded), nil
}

// isPrimaryKey reports whether err is a primary key clash: a row with the same id is stored already.
func isPrimaryKey(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == sqliteConstraintPrimaryKey
}

func isForeignKey(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && (sqliteErr.Code() == sqliteConstraintForeignKey || sqliteErr.Code() == sqliteConstraintTrigger)
}

func affected(changed int64, err error, notFound error) error {
	if err != nil {
		return repositoryError(err)
	}
	if changed == 0 {
		return notFound
	}
	return nil
}

func optionalText(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

func repositoryError(err error) error { return fmt.Errorf("%w: %w", berrors.ErrRepository, err) }
