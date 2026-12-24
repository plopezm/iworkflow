package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
	"iworkflow/internal/modules/bots/infrastructure/adapters/outbound/persistence/gen"
)

// WorkspaceAccess stores which workspaces each bot may see, in the bot_workspace_access table. It implements
// outbound.WorkspaceAccessRepository.
type WorkspaceAccess struct {
	db      *sql.DB
	queries *gen.Queries
}

var _ outbound.WorkspaceAccessRepository = (*WorkspaceAccess)(nil)

// NewWorkspaceAccess builds the store on an open database.
func NewWorkspaceAccess(db *sql.DB) *WorkspaceAccess {
	return &WorkspaceAccess{db: db, queries: gen.New(db)}
}

// ListWorkspaceAccess returns the assignments of the bot in id order. A row with no recorded real path reads as an assignment
// with none, which grants nothing.
func (w *WorkspaceAccess) ListWorkspaceAccess(ctx context.Context, botID string) ([]models.WorkspaceAccess, error) {
	rows, err := w.queries.ListBotWorkspaceAccess(ctx, botID)
	if err != nil {
		return nil, repositoryError(err)
	}
	access := make([]models.WorkspaceAccess, 0, len(rows))
	for _, row := range rows {
		item, err := models.NewWorkspaceAccess(row.WorkspaceID, row.Write != 0)
		if err != nil {
			return nil, fmt.Errorf("read workspace access of bot %s: %w", botID, err)
		}
		if row.RealPath != "" {
			item, err = item.BoundTo(row.RealPath)
			if err != nil {
				return nil, fmt.Errorf("read workspace access of bot %s: %w", botID, err)
			}
		}
		access = append(access, item)
	}
	return access, nil
}

// ReplaceWorkspaceAccess replaces every assignment of the bot in one transaction. It fails with ErrBotNotFound when the bot
// does not exist, and then changes nothing.
func (w *WorkspaceAccess) ReplaceWorkspaceAccess(ctx context.Context, botID string, access []models.WorkspaceAccess) error {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return repositoryError(err)
	}
	defer func() { _ = tx.Rollback() }()
	queries := w.queries.WithTx(tx)
	if _, err := queries.GetBot(ctx, botID); errors.Is(err, sql.ErrNoRows) {
		return berrors.ErrBotNotFound
	} else if err != nil {
		return repositoryError(err)
	}
	if err := queries.DeleteBotWorkspaceAccess(ctx, botID); err != nil {
		return repositoryError(err)
	}
	for _, item := range access {
		err := queries.InsertBotWorkspaceAccess(ctx, gen.InsertBotWorkspaceAccessParams{
			BotID: botID, WorkspaceID: item.WorkspaceID(), Write: boolInt(item.Write()), RealPath: item.RealPath(),
		})
		if err != nil {
			return repositoryError(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return repositoryError(err)
	}
	return nil
}
