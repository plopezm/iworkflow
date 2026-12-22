package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/gen"
)

// WebSettings stores the web search configuration and the per-bot fetch exceptions. It implements the port the bots use
// to read them at call time, so a change in the screens applies without a restart.
type WebSettings struct {
	queries *gen.Queries
}

var (
	_ outbound.WebSettingsStore = (*WebSettings)(nil)
	_ outbound.FetchExceptions  = (*WebSettings)(nil)
)

// NewWebSettings builds the store on an open database.
func NewWebSettings(db *sql.DB) *WebSettings { return &WebSettings{queries: gen.New(db)} }

// GetSearchSettings returns the saved search configuration; found is false while none is saved.
func (w *WebSettings) GetSearchSettings(ctx context.Context) (outbound.SearchSettings, bool, error) {
	row, err := w.queries.GetWebSearch(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return outbound.SearchSettings{}, false, nil
	}
	if err != nil {
		return outbound.SearchSettings{}, false, fmt.Errorf("get web search: %w", err)
	}
	return outbound.SearchSettings{Provider: row.Provider, BaseURL: row.BaseUrl, APIKey: row.ApiKey}, true, nil
}

// SaveSearchSettings replaces the search configuration.
func (w *WebSettings) SaveSearchSettings(ctx context.Context, settings outbound.SearchSettings) error {
	err := w.queries.UpsertWebSearch(ctx, gen.UpsertWebSearchParams{Provider: settings.Provider, BaseUrl: settings.BaseURL, ApiKey: settings.APIKey})
	if err != nil {
		return fmt.Errorf("save web search: %w", err)
	}
	return nil
}

// DeleteSearchSettings turns web search off.
func (w *WebSettings) DeleteSearchSettings(ctx context.Context) error {
	if _, err := w.queries.DeleteWebSearch(ctx); err != nil {
		return fmt.Errorf("delete web search: %w", err)
	}
	return nil
}

// ListFetchExceptions returns the exceptions of one bot.
func (w *WebSettings) ListFetchExceptions(ctx context.Context, botID string) ([]outbound.FetchException, error) {
	rows, err := w.queries.ListFetchExceptions(ctx, botID)
	if err != nil {
		return nil, fmt.Errorf("list fetch exceptions: %w", err)
	}
	out := make([]outbound.FetchException, 0, len(rows))
	for _, row := range rows {
		out = append(out, outbound.FetchException{Host: row.Host, Port: int(row.Port)})
	}
	return out, nil
}

// AllowedFor implements outbound.FetchExceptions. It never fails: when the list cannot be read, the bot gets no exception,
// which keeps the default block.
func (w *WebSettings) AllowedFor(ctx context.Context, botID string) []outbound.FetchException {
	exceptions, err := w.ListFetchExceptions(ctx, botID)
	if err != nil {
		return nil
	}
	return exceptions
}

// AddFetchException grants one exception to a bot. A port outside 0-65535 is refused with ErrInvalidFetchException before
// anything is written; 0 is any port of the host. Adding an existing exception is a no-op.
func (w *WebSettings) AddFetchException(ctx context.Context, botID string, exception outbound.FetchException) error {
	if exception.Port < 0 || exception.Port > 65535 {
		return fmt.Errorf("%w: port %d is outside 0-65535", berrors.ErrInvalidFetchException, exception.Port)
	}
	err := w.queries.InsertFetchException(ctx, gen.InsertFetchExceptionParams{BotID: botID, Host: exception.Host, Port: int64(exception.Port)})
	if err != nil {
		return fmt.Errorf("add fetch exception: %w", err)
	}
	return nil
}

// DeleteFetchException removes one exception of a bot. It fails with sql.ErrNoRows when the bot does not have it.
func (w *WebSettings) DeleteFetchException(ctx context.Context, botID string, exception outbound.FetchException) error {
	n, err := w.queries.DeleteFetchException(ctx, gen.DeleteFetchExceptionParams{BotID: botID, Host: exception.Host, Port: int64(exception.Port)})
	if err != nil {
		return fmt.Errorf("delete fetch exception: %w", err)
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
